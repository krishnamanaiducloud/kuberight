package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kuberight/kuberight/internal/config"
	"github.com/kuberight/kuberight/internal/metrics"
	"github.com/kuberight/kuberight/internal/notify"
	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/repository"
	"github.com/kuberight/kuberight/internal/usage"
)

const (
	maxSourceWarnings      = 5
	maxSourceWarningLength = 256
	// rolloutShiftThreshold is the relative CPU or memory change around a rollout that
	// makes pre-rollout usage unrepresentative.
	rolloutShiftThreshold = 0.25
	// Live advice is deliberately short-lived. Approval rechecks workload
	// identity and spec as well, so this bounds metric staleness independently
	// of Kubernetes configuration changes.
	recommendationValidity = 24 * time.Hour
)

// attributedUsageSource is implemented by the Prometheus source. It binds
// every sample to pod UIDs resolved from immutable Kubernetes owner chains.
type attributedUsageSource interface {
	HistoryForIdentity(context.Context, usage.Subject, usage.WorkloadIdentity, usage.Window) (usage.History, error)
	EventsForIdentity(context.Context, usage.Subject, usage.WorkloadIdentity, usage.Window) (usage.Events, error)
}

// resourceChangeSource reports when attributed pods' requests or limits last
// changed, which starts the stability cooldown.
type resourceChangeSource interface {
	ResourceChangedAt(context.Context, usage.Subject, usage.WorkloadIdentity, usage.Window) (*time.Time, error)
}

// maximumPriorRecommendations bounds the history compared for oscillation
// and confirmation.
const maximumPriorRecommendations = 20

// priorRecommendations returns recent Prometheus-backed recommendations for
// the same container, newest first. A store failure only disables the
// history-based checks; it never blocks generation.
func (server *apiServer) priorRecommendations(ctx context.Context, spec WorkloadSpec, container string) ([]optimizer.PriorRecommendation, error) {
	result, err := server.repository.ListRecommendations(ctx, repository.ListOptions{Page: 1, PageSize: 100, Namespace: spec.Namespace, Workload: spec.Name, Sort: "createdAt", Order: "desc"})
	if err != nil {
		return nil, err
	}
	priors := make([]optimizer.PriorRecommendation, 0, maximumPriorRecommendations)
	for _, record := range result.Items {
		if record.Kind != spec.Kind || record.Container != container || record.Source != repository.SourcePrometheus || (record.Cluster != "" && spec.Cluster != "" && record.Cluster != spec.Cluster) {
			continue
		}
		priors = append(priors, optimizer.PriorRecommendation{
			CreatedAt: record.CreatedAt, CurrentCPURequestMilli: record.CurrentCPURequestMilli, CPURequestMilli: record.CPURequestMilli,
			CurrentMemoryRequestBytes: record.CurrentMemoryRequestBytes, MemoryRequestBytes: record.MemoryRequestBytes,
		})
		if len(priors) == maximumPriorRecommendations {
			break
		}
	}
	return priors, nil
}

// maximumRecordedReplicas bounds the per-pod evidence stored with a
// recommendation. Historical attribution can discover many replaced pods, so
// live pods come first and then the least complete historical pods.
const maximumRecordedReplicas = 256

func recommendationReplicaCoverage(coverage *usage.ReplicaCoverage) *optimizer.ReplicaCoverage {
	if coverage == nil {
		return nil
	}
	result := &optimizer.ReplicaCoverage{
		Attribution: coverage.Attribution, EffectiveStart: coverage.EffectiveStart,
		ExpectedReplicas: coverage.ExpectedReplicas, PeakExpectedReplicas: coverage.PeakExpectedReplicas, MinimumExpectedReplicas: coverage.MinimumExpectedReplicas,
		Revisions: coverage.Revisions, ScalingEvents: coverage.ScalingEvents,
		ExpectedReplicaHistoryCoverage: coverage.ExpectedReplicaHistoryCoverage, IdentityCoverage: coverage.IdentityCoverage,
		ActiveSteps: coverage.ActiveSteps, ScaledToZeroSteps: coverage.ScaledToZeroSteps, AmbiguousSteps: coverage.AmbiguousSteps, UnattributedSteps: coverage.UnattributedSteps,
		DiscoveredReplicas: coverage.DiscoveredReplicas,
		ObservedReplicas:   coverage.ObservedReplicas, MissingReplicas: coverage.MissingReplicas,
		ActiveReplicas: coverage.ActiveReplicas, TerminatedReplicas: coverage.TerminatedReplicas,
		CPUObservedReplicas: coverage.CPUObservedReplicas, MemoryObservedReplicas: coverage.MemoryObservedReplicas,
		CPUReplicaCoverage: coverage.CPUReplicaCoverage, MemoryReplicaCoverage: coverage.MemoryReplicaCoverage,
		CPUTemporalCoverage: coverage.CPUTemporalCoverage, MemoryTemporalCoverage: coverage.MemoryTemporalCoverage,
		CPUImbalanceRatio: coverage.CPUImbalanceRatio, MemoryImbalanceRatio: coverage.MemoryImbalanceRatio,
		Complete: coverage.Complete, Replicas: make([]optimizer.ReplicaQuality, 0, min(len(coverage.Observations), maximumRecordedReplicas)),
	}
	for _, bucket := range coverage.Timeline {
		result.Timeline = append(result.Timeline, optimizer.CoverageBucket{
			Start: bucket.Start, End: bucket.End, ExpectedReplicas: bucket.ExpectedReplicas,
			CPUObservedReplicas: bucket.CPUObservedReplicas, MemoryObservedReplicas: bucket.MemoryObservedReplicas,
			PopulationKnown: bucket.PopulationKnown, ActiveSteps: bucket.ActiveSteps,
		})
	}
	observations := slices.Clone(coverage.Observations)
	sort.SliceStable(observations, func(left, right int) bool {
		if observations[left].Live != observations[right].Live {
			return observations[left].Live
		}
		return min(observations[left].CPUCoverage, observations[left].MemoryCoverage) < min(observations[right].CPUCoverage, observations[right].MemoryCoverage)
	})
	for _, replica := range observations[:min(len(observations), maximumRecordedReplicas)] {
		result.Replicas = append(result.Replicas, optimizer.ReplicaQuality{
			Pod: replica.Pod, UID: replica.UID, Phase: replica.Phase, Revision: replica.Revision, Live: replica.Live, Active: replica.Active,
			CPUCoverage: replica.CPUCoverage, MemoryCoverage: replica.MemoryCoverage,
		})
	}
	return result
}

func (server *apiServer) repositoryFailure(w http.ResponseWriter, r *http.Request, operation string, err error) {
	server.logger.Error("repository operation failed", "request_id", requestIDFromContext(r.Context()), "operation", operation, "error", err)
	if errors.Is(err, context.DeadlineExceeded) {
		respondError(w, r, http.StatusGatewayTimeout, "repository_timeout", "the recommendation store did not respond in time")
		return
	}
	respondError(w, r, http.StatusServiceUnavailable, "repository_unavailable", "the recommendation store is unavailable")
}

func validRecommendationID(id string) bool {
	return len(id) >= 5 && len(id) <= 64 && strings.HasPrefix(id, "rec_")
}

func (server *apiServer) listRecommendations(w http.ResponseWriter, r *http.Request) {
	server.recommendationList(w, r, "recommendations", r.URL.Query().Get("reviewStatus"))
}

// approvals lists recommendations awaiting review by default. Approval
// records a decision only; it never applies a change to a workload.
func (server *apiServer) approvals(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("reviewStatus")
	switch status {
	case "":
		status = repository.ReviewPending
	case "all":
		status = ""
	}
	server.recommendationList(w, r, "approvals", status)
}

func (server *apiServer) recommendationList(w http.ResponseWriter, r *http.Request, resource, reviewStatus string) {
	page, pageSize, err := parsePagination(r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	query := r.URL.Query()
	options := repository.ListOptions{
		Page: page, PageSize: pageSize, Namespace: query.Get("namespace"), Workload: query.Get("workload"),
		Confidence: query.Get("confidence"), Risk: query.Get("risk"), ReviewStatus: reviewStatus,
		Filter: query.Get("filter"), Sort: query.Get("sort"), Order: query.Get("order"),
		LatestOnly: query.Get("latest") == "true",
	}
	if options.Sort == "" {
		options.Sort = "createdAt"
	}
	if options.Order == "" {
		options.Order = "desc"
	}
	if !contains([]string{"createdAt", "namespace", "workload", "confidence", "risk"}, options.Sort) || !contains([]string{"asc", "desc"}, options.Order) {
		respondError(w, r, http.StatusBadRequest, "invalid_sort", "sort or order is not supported")
		return
	}
	if options.Confidence != "" && !contains([]string{"low", "medium", "high"}, options.Confidence) || options.Risk != "" && !contains([]string{"low", "medium", "high"}, options.Risk) {
		respondError(w, r, http.StatusBadRequest, "invalid_filter", "confidence and risk filters must be low, medium, or high")
		return
	}
	if options.ReviewStatus != "" && !contains([]string{repository.ReviewPending, repository.ReviewApproved, repository.ReviewRejected}, options.ReviewStatus) {
		respondError(w, r, http.StatusBadRequest, "invalid_filter", "reviewStatus must be pending, approved, or rejected")
		return
	}
	if latest := query.Get("latest"); latest != "" && latest != "true" && latest != "false" {
		respondError(w, r, http.StatusBadRequest, "invalid_filter", "latest must be true or false")
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "list", Resource: resource, Namespace: options.Namespace}) {
		return
	}
	result, err := server.repository.ListRecommendations(r.Context(), options)
	if err != nil {
		server.repositoryFailure(w, r, "list recommendations", err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"items":      result.Items,
		"pagination": map[string]int{"page": result.Page, "pageSize": result.PageSize, "total": result.Total},
		"status":     Availability{Available: true, Source: server.repository.Kind()},
	})
}

func (server *apiServer) getRecommendation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validRecommendationID(id) {
		respondError(w, r, http.StatusBadRequest, "invalid_id", "recommendation identifier is invalid")
		return
	}
	record, err := server.repository.GetRecommendation(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		respondError(w, r, http.StatusNotFound, "not_found", "recommendation was not found")
		return
	}
	if err != nil {
		server.repositoryFailure(w, r, "get recommendation", err)
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "get", Resource: "recommendations", Namespace: record.Namespace, Name: id}) {
		return
	}
	if server.protectAPI && record.ReviewStatus == repository.ReviewPending {
		if store, ok := server.repository.(interface {
			HoldUntil(context.Context, string) (*time.Time, error)
		}); ok {
			record.CanSnooze = true
			record.SnoozeUntil, err = store.HoldUntil(r.Context(), id)
			if err != nil {
				server.repositoryFailure(w, r, "load review hold", err)
				return
			}
		}
	}
	respondJSON(w, http.StatusOK, record)
}

func (server *apiServer) calculateRecommendation(w http.ResponseWriter, r *http.Request) {
	if server.config.OperationMode == config.ModeObserve {
		respondError(w, r, http.StatusForbidden, "operation_disabled", "recommendation generation is disabled in observe mode")
		return
	}
	var input optimizer.Input
	if err := decodeJSON(w, r, &input); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "create", Resource: "recommendations", Namespace: input.Namespace}) {
		return
	}
	recommendation, err := optimizer.Recommend(input)
	if err != nil {
		respondError(w, r, http.StatusUnprocessableEntity, "invalid_recommendation_input", err.Error())
		return
	}
	server.storeRecommendation(w, r, recommendation, input, repository.SourceRequest)
}

// generateRequest asks KubeRight to read a workload's live configuration and
// Prometheus usage, then calculate a recommendation server-side.
type generateRequest struct {
	Namespace   string `json:"namespace"`
	Kind        string `json:"kind"`
	Workload    string `json:"workload"`
	Container   string `json:"container"`
	Criticality string `json:"criticality,omitempty"`
	Window      string `json:"window,omitempty"`
	// Profile names a built-in policy. An explicit Policy takes precedence.
	Profile string            `json:"profile,omitempty"`
	Policy  *optimizer.Policy `json:"policy,omitempty"`
	// DryRun calculates and returns the recommendation without storing or
	// auditing it, so callers can tune a policy interactively.
	DryRun bool `json:"dryRun,omitempty"`
}

// parseDuration parses an optional lookback between minimum and 30 days.
func parseDuration(raw string, fallback, minimum time.Duration) (time.Duration, error) {
	window := fallback
	if raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return 0, errors.New("window must be a duration such as 168h")
		}
		window = parsed
	}
	if window < minimum || window > 30*24*time.Hour {
		return 0, fmt.Errorf("window must be between %s and 720h", minimum)
	}
	return window, nil
}

// parseWindow validates a caller-supplied lookback against the step and the
// Prometheus point bound. An empty value selects the configured default.
func parseWindow(raw string, fallback, step, minimum time.Duration) (time.Duration, error) {
	window, err := parseDuration(raw, fallback, minimum)
	if err != nil {
		return 0, err
	}
	if window <= step || window/step+1 > config.MaximumQueryPoints {
		return 0, fmt.Errorf("window must contain between 2 and %d steps of %s", config.MaximumQueryPoints, step)
	}
	return window, nil
}

func (server *apiServer) resolveWorkload(w http.ResponseWriter, r *http.Request, subject usage.Subject) (WorkloadSpec, ContainerSpec, bool) {
	resolver, ok := server.provider.(WorkloadResolver)
	if server.provider == nil || !ok {
		respondError(w, r, http.StatusServiceUnavailable, "integration_not_configured", "Kubernetes inventory is not configured, so current workload resources cannot be read")
		return WorkloadSpec{}, ContainerSpec{}, false
	}
	spec, err := resolver.Workload(r.Context(), subject.Namespace, subject.Kind, subject.Workload)
	switch {
	case errors.Is(err, ErrWorkloadNotFound):
		respondError(w, r, http.StatusNotFound, "workload_not_found", "the workload was not found")
		return WorkloadSpec{}, ContainerSpec{}, false
	case errors.Is(err, ErrWorkloadOutOfScope):
		respondError(w, r, http.StatusUnprocessableEntity, "workload_out_of_scope", err.Error())
		return WorkloadSpec{}, ContainerSpec{}, false
	case err != nil:
		server.logger.Error("workload lookup failed", "request_id", requestIDFromContext(r.Context()), "error", err)
		respondError(w, r, http.StatusServiceUnavailable, "dependency_unavailable", "the Kubernetes inventory is unavailable")
		return WorkloadSpec{}, ContainerSpec{}, false
	}
	if spec.PodBudget {
		respondError(w, r, http.StatusUnprocessableEntity, "pod_level_budget", "Review the pod-level resource budget before sizing individual containers")
		return WorkloadSpec{}, ContainerSpec{}, false
	}
	container, found := spec.Container(subject.Container)
	if !found && spec.IsInitContainer(subject.Container) {
		respondError(w, r, http.StatusUnprocessableEntity, "unsupported_container", "unsupported: init containers run to completion before the application starts, so their brief usage history cannot be sized safely; native sidecars (restartPolicy Always) are supported")
		return WorkloadSpec{}, ContainerSpec{}, false
	}
	if !found {
		respondError(w, r, http.StatusNotFound, "container_not_found", "the container was not found in the workload")
		return WorkloadSpec{}, ContainerSpec{}, false
	}
	return spec, container, true
}

func (server *apiServer) usageFailure(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, usage.ErrAttributionIncomplete) {
		respondError(w, r, http.StatusUnprocessableEntity, "metric_attribution_incomplete", err.Error())
		return
	}
	if errors.Is(err, usage.ErrInsufficientHistory) {
		respondError(w, r, http.StatusUnprocessableEntity, "insufficient_history", err.Error())
		return
	}
	if errors.Is(err, usage.ErrNoData) {
		respondError(w, r, http.StatusUnprocessableEntity, "no_usage_data", "Prometheus has no CPU or memory usage for this container in the requested window")
		return
	}
	failure := metrics.FailureOf(err)
	if failure == metrics.FailureCanceled {
		// The browser went away (navigation, a newer request); Prometheus is fine.
		server.logger.Debug("usage query canceled by the caller", "request_id", requestIDFromContext(r.Context()))
		respondError(w, r, http.StatusServiceUnavailable, "request_canceled", "the request was canceled")
		return
	}
	server.logger.Error("usage query failed", "request_id", requestIDFromContext(r.Context()), "failure", string(failure), "error", err)
	if failure == metrics.FailureTimeout || errors.Is(err, context.DeadlineExceeded) {
		respondError(w, r, http.StatusGatewayTimeout, "dependency_timeout", "Prometheus did not respond in time")
		return
	}
	message := "Prometheus is unavailable"
	if queryError, ok := metrics.AsQueryError(err); ok && queryError.Message != "" {
		message += ": " + queryError.Message
	}
	respondError(w, r, http.StatusServiceUnavailable, "dependency_unavailable", message)
}

func (server *apiServer) generateRecommendation(w http.ResponseWriter, r *http.Request) {
	var request generateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	// A dry run stores nothing, so it remains available in observe mode.
	if server.config.OperationMode == config.ModeObserve && !request.DryRun {
		respondError(w, r, http.StatusForbidden, "operation_disabled", "recommendation generation is disabled in observe mode; use dryRun to preview")
		return
	}
	policy := request.Policy
	if policy == nil && request.Profile != "" {
		profile, found := optimizer.ProfileByName(request.Profile)
		if !found {
			respondError(w, r, http.StatusBadRequest, "invalid_request", "profile must be conservative, balanced, or aggressive")
			return
		}
		policy = &profile
	}
	subject := usage.Subject{Namespace: request.Namespace, Kind: request.Kind, Workload: request.Workload, Container: request.Container}
	if err := subject.Validate(); err != nil {
		respondError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	step := server.config.RecommendationStep
	window, err := parseWindow(request.Window, server.config.RecommendationWindow, step, time.Hour)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "create", Resource: "recommendations", Namespace: request.Namespace}) {
		return
	}
	if server.usage == nil {
		respondError(w, r, http.StatusServiceUnavailable, "integration_not_configured", "Prometheus is not configured; set KUBERIGHT_PROMETHEUS_URL or submit samples to /api/v1/recommendations:calculate")
		return
	}
	spec, container, ok := server.resolveWorkload(w, r, subject)
	if !ok {
		return
	}
	matchedPolicy := ""
	if policy == nil {
		record, policyErr := server.repository.ResolvePolicy(r.Context(), repository.PolicyScope{
			Cluster: spec.Cluster, Namespace: spec.Namespace, Kind: spec.Kind, Workload: spec.Name, Container: container.Name,
		})
		switch {
		case policyErr == nil:
			resolved := record.Policy
			policy = &resolved
			matchedPolicy = record.Name + " (" + record.ID + ")"
		case errors.Is(policyErr, repository.ErrNotFound):
			// No persisted match means the optimizer's balanced default.
		default:
			server.repositoryFailure(w, r, "resolve recommendation policy", policyErr)
			return
		}
	}
	// Use a second-aligned endpoint everywhere: Prometheus range parameters,
	// provenance timestamps, expiry, and the query fingerprint must describe
	// exactly the same observation window.
	queryWindow := usage.Window{Duration: window, Step: step, End: server.now().UTC().Truncate(time.Second)}
	evidence, err := server.collectEvidence(r.Context(), subject, spec, container, policy, queryWindow, request.Criticality)
	if err != nil {
		server.usageFailure(w, r, err)
		return
	}
	input, history, events := evidence.input, evidence.history, evidence.events
	warnings := []string{}
	if matchedPolicy != "" {
		warnings = append(warnings, "effective persisted policy: "+matchedPolicy)
	}
	warnings = append(warnings, evidence.warnings...)
	recommendation, err := optimizer.Recommend(input)
	if err != nil {
		respondError(w, r, http.StatusUnprocessableEntity, "invalid_recommendation_input", err.Error())
		return
	}
	// Volatile or changing usage gets a shorter validity than the default.
	if assessment := recommendation.Assessment; assessment != nil && assessment.ValidForSeconds > 0 {
		expires := queryWindow.End.Add(time.Duration(assessment.ValidForSeconds) * time.Second)
		recommendation.Provenance.ExpiresAt = &expires
	}
	warnings = append(warnings, evidence.informational...)
	recommendation.Warnings = append(recommendation.Warnings, warnings...)
	if request.DryRun {
		respondJSON(w, http.StatusOK, map[string]any{
			"dryRun": true, "recommendation": recommendation, "source": repository.SourcePrometheus,
			"window": window.String(), "step": step.String(), "events": events, "replicaCoverage": history.ReplicaCoverage,
		})
		return
	}
	server.storeRecommendation(w, r, recommendation, request, repository.SourcePrometheus)
}

// maximumQualityIssues and maximumQualityIssueLength match the optimizer's
// input bounds, so verbose coverage evidence never turns into a 422.
const (
	maximumQualityIssues      = 32
	maximumQualityIssueLength = 256
)

// recommendationEvidence is everything one Prometheus-backed recommendation
// is calculated from. Interactive generation and fleet scans share it, so a
// scheduled recommendation can never apply weaker safeguards.
type recommendationEvidence struct {
	input   optimizer.Input
	history usage.History
	events  usage.Events
	// warnings precede the optimizer's own warnings; informational follow.
	warnings, informational []string
}

func boundedIssues(issues []string) []string {
	bounded := make([]string, 0, min(len(issues), maximumQualityIssues))
	seen := map[string]bool{}
	for _, issue := range issues {
		issue = truncate(strings.TrimSpace(issue), maximumQualityIssueLength)
		if issue == "" || seen[issue] {
			continue
		}
		if len(bounded) == maximumQualityIssues-1 && len(issues) > maximumQualityIssues {
			bounded = append(bounded, "additional data-quality issues were omitted")
			break
		}
		seen[issue] = true
		bounded = append(bounded, issue)
	}
	return bounded
}

// collectEvidence reads attributed history and events, trims history that a
// material rollout made obsolete, and assembles the optimizer input with
// provenance. Missing per-replica event evidence blocks reductions.
func (server *apiServer) collectEvidence(ctx context.Context, subject usage.Subject, spec WorkloadSpec, container ContainerSpec, policy *optimizer.Policy, queryWindow usage.Window, criticality string) (recommendationEvidence, error) {
	var (
		evidence         recommendationEvidence
		err              error
		metricIdentity   *usage.WorkloadIdentity
		exactSource      attributedUsageSource
		exactAttribution bool
	)
	if spec.MetricIdentity != nil {
		identity := spec.MetricIdentity.ForContainer(container.Name)
		metricIdentity = &identity
		exactSource, exactAttribution = server.usage.(attributedUsageSource)
		if !exactAttribution {
			return evidence, fmt.Errorf("%w: the configured metric source cannot query exact pod UIDs", usage.ErrAttributionIncomplete)
		}
		evidence.history, err = exactSource.HistoryForIdentity(ctx, subject, identity, queryWindow)
	} else {
		// Non-Kubernetes test and extension providers can retain the legacy
		// interface. The built-in Kubernetes provider always supplies identity.
		evidence.history, err = server.usage.History(ctx, subject, queryWindow)
	}
	if err != nil {
		return evidence, err
	}
	history := &evidence.history
	eventQualityIssues := []string{}
	if exactAttribution {
		evidence.events, err = exactSource.EventsForIdentity(ctx, subject, *metricIdentity, queryWindow)
	} else {
		evidence.events, err = server.usage.Events(ctx, subject, queryWindow)
	}
	if err != nil {
		server.logger.Warn("restart and OOM query failed", "request_id", requestIDFromContext(ctx), "error", err)
		evidence.warnings = append(evidence.warnings, "restart and OOM history could not be read; review container events before applying")
		eventQualityIssues = append(eventQualityIssues, "restart and OOM history could not be verified")
	} else if !evidence.events.Available {
		evidence.warnings = append(evidence.warnings, "kube-state-metrics restart and OOM history is missing or incomplete for one or more replicas")
		eventQualityIssues = append(eventQualityIssues, "restart and OOM history is unavailable or incomplete")
	} else if !evidence.events.OOMAvailable {
		evidence.warnings = append(evidence.warnings, "some exits could not be classified because termination evidence is missing, ambiguous, or only describes the latest restart")
		eventQualityIssues = append(eventQualityIssues, "OOM history could not be verified for containers that restarted")
	}
	events := evidence.events
	if container.CPULimitMilli > 0 && !events.ThrottlingAvailable {
		evidence.warnings = append(evidence.warnings, "CPU throttling metrics are missing or incomplete for a CPU-limited container")
		eventQualityIssues = append(eventQualityIssues, optimizer.MissingCPUThrottlingIssue)
	}
	if events.ThrottlingAvailable && events.ThrottlingRatio == 0 && events.ThrottlingPeakRatio == 0 && events.ThrottlingMaxRatio == 0 {
		evidence.warnings = append(evidence.warnings, "no CPU throttling was observed in the window")
	}
	// Usage recorded before a rollout that materially changed it describes
	// code that no longer runs, so size from post-rollout samples instead.
	rolloutIssues := []string{}
	recentRollout := false
	rollouts, rolloutErr := server.usage.Rollouts(ctx, subject, history.Start, history.End)
	if rolloutErr == nil && len(rollouts) == 0 && metricIdentity != nil {
		// kube_replicaset_created is not exported on OpenShift; the API's
		// UID-verified ReplicaSets date the retained revisions instead.
		rollouts = usage.RolloutsFromOwners(subject, metricIdentity.Owners, history.Start, history.End)
	}
	if rolloutErr == nil {
		if at, change := latestRolloutShift(history.CPU, history.Memory, rollouts); !at.IsZero() {
			minimumSamples := optimizer.DefaultPolicy().MinimumSamples
			if policy != nil && policy.MinimumSamples > 0 {
				minimumSamples = policy.MinimumSamples
			}
			cpuAfter, memoryAfter := history.CPU.Since(at), history.Memory.Since(at)
			paired, pairedMemory, _ := usage.AlignPoints(cpuAfter, memoryAfter)
			if len(paired.Points) >= minimumSamples && len(pairedMemory.Points) >= minimumSamples &&
				paired.Points[0].Timestamp.Equal(pairedMemory.Points[0].Timestamp) {
				history.CPU, history.Memory = cpuAfter, memoryAfter
				recentRollout = true
				evidence.warnings = append(evidence.warnings, fmt.Sprintf("%s after the rollout at %s. Only the %d paired post-rollout samples were used", change, at.Format(time.RFC3339), len(paired.Points)))
			} else {
				rolloutIssues = append(rolloutIssues, fmt.Sprintf("%s after the rollout at %s and too few paired post-rollout samples exist", change, at.Format(time.RFC3339)))
			}
		}
	}
	// The optimizer correlates CPU and memory index by index; a rate has no
	// value at the first step after a restart, so pair the grids by time.
	var folded int
	history.CPU, history.Memory, folded = usage.AlignPoints(history.CPU, history.Memory)
	if folded > 0 {
		evidence.informational = append(evidence.informational, fmt.Sprintf("%d CPU or memory samples without a counterpart at the same step, typically the first step after a restart, were merged into the nearest shared step by maximum", folded))
	}
	blockingCPU, informationalCPU := history.CPU.QualityIssues()
	if len(history.CPU.Points) > 0 && len(history.Memory.Points) > 0 && !history.CPU.Points[0].Timestamp.Equal(history.Memory.Points[0].Timestamp) {
		blockingCPU = append(blockingCPU, "CPU and memory have no shared sample timestamps")
	}
	blockingCPU = append(blockingCPU, rolloutIssues...)
	blockingMemory, informationalMemory := history.Memory.QualityIssues()
	issues := append(append([]string{}, blockingCPU...), blockingMemory...)
	if history.ReplicaCoverage != nil {
		issues = append(issues, history.ReplicaCoverage.Issues...)
	}
	issues = append(issues, eventQualityIssues...)
	evidence.input = optimizer.Input{
		Cluster: spec.Cluster, Namespace: spec.Namespace, Kind: spec.Kind, Workload: spec.Name, Container: container.Name,
		Criticality:      criticality,
		CPURequestsMilli: container.CPURequestMilli, MemoryRequestsBytes: container.MemoryRequestBytes,
		CPULimitMilli: container.CPULimitMilli, MemoryLimitBytes: container.MemoryLimitBytes,
		CPUSamplesMilli: history.CPU.Values(), MemorySamplesBytes: history.Memory.Values(),
		SampleIntervalSeconds:           int64(queryWindow.Step / time.Second),
		ObservedContainerRestarts:       events.Restarts,
		ObservedOOMKills:                events.OOMKills,
		ObservedOOMAvailable:            events.OOMAvailable,
		ObservedCPUThrottlingAvailable:  events.ThrottlingAvailable,
		ObservedCPUThrottlingRatio:      events.ThrottlingRatio,
		ObservedCPUThrottlingPeakRatio:  events.ThrottlingPeakRatio,
		ObservedCPUThrottlingMaxRatio:   events.ThrottlingMaxRatio,
		ObservedCPUPressureRatio:        events.CPUPressureRatio,
		ObservedCPUPressurePeakRatio:    events.CPUPressurePeakRatio,
		ObservedCPUPressureAvailable:    events.CPUPressureAvailable,
		ObservedMemoryPressureAvailable: events.MemoryPressureAvailable,
		ObservedMemoryPressurePeakRatio: events.MemoryPressurePeakRatio,
		SamplesStartTime:                firstSampleTime(history.CPU),
		Replicas:                        spec.Replicas,
		DataQualityIssues:               boundedIssues(issues),
		ReplicaCoverage:                 recommendationReplicaCoverage(history.ReplicaCoverage),
		Autoscaling: optimizer.AutoscalingContext{
			HPAUtilizationBased: spec.HPAUtilizationBased,
			VPAControlsCPU:      container.VPAControlsCPU,
			VPAControlsMemory:   container.VPAControlsMemory,
			KEDAEnabled:         spec.KEDAEnabled,
		},
		Runtime: container.Runtime,
		Policy:  policy,
		Provenance: optimizer.Provenance{
			WorkloadUID:             spec.UID,
			WorkloadGeneration:      spec.Generation,
			WorkloadResourceVersion: spec.ResourceVersion,
			SourceSpecFingerprint:   spec.SourceSpecFingerprint,
			ObservationStart:        observationStart(*history, queryWindow),
			ObservationEnd:          timePointer(queryWindow.End),
			QueryFingerprint:        usage.RecommendationQueryFingerprint(subject, queryWindow),
			ExpiresAt:               timePointer(queryWindow.End.Add(recommendationValidity)),
		},
		RecentRollout: recentRollout,
	}
	if exactAttribution {
		fingerprint, fingerprintErr := usage.AttributedRecommendationQueryFingerprint(subject, *metricIdentity, queryWindow)
		if fingerprintErr != nil {
			return evidence, fingerprintErr
		}
		evidence.input.Provenance.QueryFingerprint = fingerprint
	}
	if changes, ok := server.usage.(resourceChangeSource); ok && exactAttribution {
		cooldownHours := optimizer.DefaultPolicy().CooldownHours
		if policy != nil && policy.CooldownHours > 0 {
			cooldownHours = policy.CooldownHours
		}
		changeWindow := changeHistoryWindow(queryWindow, time.Duration(cooldownHours)*time.Hour)
		changedAt, changeErr := changes.ResourceChangedAt(ctx, subject, *metricIdentity, changeWindow)
		if changeErr != nil {
			server.logger.Warn("resource change history query failed", "request_id", requestIDFromContext(ctx), "error", changeErr)
			evidence.informational = append(evidence.informational, "the request and limit change history could not be read, so the stability cooldown was not evaluated")
		}
		evidence.input.LastResourceChangeAt = changedAt
	}
	if priors, priorErr := server.priorRecommendations(ctx, spec, container.Name); priorErr != nil {
		server.logger.Warn("prior recommendation lookup failed", "request_id", requestIDFromContext(ctx), "error", priorErr)
		evidence.informational = append(evidence.informational, "earlier recommendations could not be read, so oscillation and confirmation checks were not evaluated")
	} else {
		evidence.input.PriorRecommendations = priors
	}
	evidence.warnings = append(evidence.warnings, server.assessmentContext(ctx, &evidence.input, spec, *history)...)
	evidence.informational = append(evidence.informational, informationalCPU...)
	evidence.informational = append(evidence.informational, informationalMemory...)
	evidence.informational = append(evidence.informational, history.Notes...)
	evidence.informational = append(evidence.informational, spec.Warnings...)
	for index, warning := range history.Warnings {
		if index == maxSourceWarnings {
			break
		}
		evidence.informational = append(evidence.informational, "Prometheus: "+truncate(warning, maxSourceWarningLength))
	}
	return evidence, nil
}

func truncate(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	cut := maximum
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

// storeRecommendation persists a recommendation and its audit event in one
// transaction. The idempotency fingerprint covers the caller's request so a
// replay returns the original record even when live data has since changed.
func (server *apiServer) storeRecommendation(w http.ResponseWriter, r *http.Request, recommendation optimizer.Recommendation, request any, source string) {
	payload, err := json.Marshal(request)
	if err != nil {
		respondError(w, r, http.StatusInternalServerError, "internal_error", "could not fingerprint the recommendation request")
		return
	}
	fingerprintDigest := sha256.Sum256(append([]byte(source+"\x00"), payload...))
	principal, ok := principalFromContext(r.Context())
	if !ok {
		principal = anonymousPrincipal
	}
	var (
		record  repository.RecommendationRecord
		created bool
	)
	err = server.repository.InTransaction(r.Context(), func(ctx context.Context, tx repository.Transaction) error {
		var createErr error
		record, created, createErr = tx.CreateRecommendation(ctx, recommendation, repository.CreateOptions{
			IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
			Scope:          principal.Username + "\x00" + principal.UID + "\x00" + recommendation.Namespace,
			Fingerprint:    hex.EncodeToString(fingerprintDigest[:]),
			CreatedBy:      principal.Username,
			Source:         source,
		})
		if createErr != nil {
			return createErr
		}
		action := "replay"
		if created {
			action = "create"
		}
		return tx.AppendAuditEvent(ctx, server.auditEvent(r, principal, action, "recommendations/"+record.ID, record.Namespace))
	})
	switch {
	case errors.Is(err, repository.ErrIdempotencyConflict):
		respondError(w, r, http.StatusConflict, "idempotency_conflict", err.Error())
		return
	case errors.Is(err, repository.ErrInvalidIdempotency):
		respondError(w, r, http.StatusBadRequest, "invalid_idempotency_key", err.Error())
		return
	case err != nil:
		server.repositoryFailure(w, r, "create recommendation", err)
		return
	}
	status := http.StatusOK
	if created {
		server.metrics.observeRecommendation(record.Confidence, record.Risk)
		server.notify(notify.RecommendationCreated, record, principal.Username, "")
		status = http.StatusCreated
	}
	w.Header().Set("Location", "/api/v1/recommendations/"+record.ID)
	respondJSON(w, status, record)
}

func (server *apiServer) auditEvent(r *http.Request, principal Principal, action, resource, namespace string) repository.AuditEvent {
	actor := principal.Username
	if actor == "" {
		actor = "unknown"
	}
	requestID := requestIDFromContext(r.Context())
	if requestID == "" {
		requestID = "unknown"
	}
	return repository.AuditEvent{
		Timestamp: server.now().UTC(), Actor: truncate(actor, 512), Action: action, Resource: resource,
		Namespace: namespace, Outcome: "success", RequestID: requestID,
	}
}

type reviewRequest struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment,omitempty"`
}

func (server *apiServer) reviewRecommendation(w http.ResponseWriter, r *http.Request) {
	if server.config.OperationMode == config.ModeObserve {
		respondError(w, r, http.StatusForbidden, "operation_disabled", "recommendation reviews are disabled in observe mode")
		return
	}
	id := r.PathValue("id")
	if !validRecommendationID(id) {
		respondError(w, r, http.StatusBadRequest, "invalid_id", "recommendation identifier is invalid")
		return
	}
	var request reviewRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	status := map[string]string{"approve": repository.ReviewApproved, "reject": repository.ReviewRejected}[request.Decision]
	snooze := request.Decision == "snooze"
	if status == "" && !snooze {
		respondError(w, r, http.StatusBadRequest, "invalid_request", "decision must be approve, reject or snooze")
		return
	}
	request.Comment = strings.TrimSpace(request.Comment)
	if snooze && (request.Comment == "" || len(request.Comment) > 1024) {
		respondError(w, r, 400, "invalid_request", "A snooze reason of up to 1024 bytes is required")
		return
	}
	if status == repository.ReviewApproved && server.identity != nil && request.Comment == "" {
		respondError(w, r, 400, "invalid_request", "Provide a reason for this approval")
		return
	}
	if status == repository.ReviewRejected && request.Comment == "" {
		respondError(w, r, http.StatusBadRequest, "invalid_request", "a comment explaining the rejection is required")
		return
	}
	record, err := server.repository.GetRecommendation(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		respondError(w, r, http.StatusNotFound, "not_found", "recommendation was not found")
		return
	}
	if err != nil {
		server.repositoryFailure(w, r, "get recommendation", err)
		return
	}
	// Reviews are authorized like the Kubernetes CSR approval subresource.
	if !server.authorize(w, r, AccessAttributes{Verb: "update", Resource: "recommendations", Subresource: "approval", Namespace: record.Namespace, Name: id}) {
		return
	}
	principal, _ := principalFromContext(r.Context())
	if status == repository.ReviewApproved {
		// Hold, insufficient-data, and unsupported advice cannot be approved;
		// it can still be rejected with a comment.
		if approvable, reason := record.Approvable(); !approvable {
			respondError(w, r, http.StatusConflict, "recommendation_not_approvable", reason)
			return
		}
		staleReason, freshnessErr := server.recommendationStaleness(r.Context(), record)
		if freshnessErr != nil {
			server.logger.Warn("recommendation freshness check failed", "request_id", requestIDFromContext(r.Context()), "recommendation_id", id, "error", freshnessErr)
			respondError(w, r, http.StatusServiceUnavailable, "freshness_check_unavailable", "the live workload could not be verified; retry before approving")
			return
		}
		if staleReason != "" {
			respondError(w, r, http.StatusConflict, "recommendation_stale", staleReason+"; generate a new recommendation")
			return
		}
	}
	var reviewed repository.RecommendationRecord
	err = server.repository.InTransaction(r.Context(), func(ctx context.Context, tx repository.Transaction) error {
		var reviewErr error
		if hold, ok := tx.(interface {
			ReviewHold(context.Context, string, time.Time, string, string) error
		}); ok && server.protectAPI {
			until := time.Time{}
			if snooze {
				until = server.now().UTC().Add(24 * time.Hour)
			}
			if e := hold.ReviewHold(ctx, id, until, principal.Username, request.Comment); e != nil {
				return e
			}
			if snooze {
				reviewed = record
				reviewed.SnoozeUntil = &until
				reviewed.CanSnooze = true
				return tx.AppendAuditEvent(ctx, server.auditEvent(r, principal, "snooze", "recommendations/"+id, record.Namespace))
			}
		} else if snooze {
			return repository.ErrInvalidReview
		}
		reviewed, reviewErr = tx.ReviewRecommendation(ctx, id, repository.ReviewDecision{
			Status: status, Reviewer: truncate(principal.Username, 512), Comment: request.Comment, At: server.now(),
		})
		if reviewErr != nil {
			return reviewErr
		}
		return tx.AppendAuditEvent(ctx, server.auditEvent(r, principal, request.Decision, "recommendations/"+id, reviewed.Namespace))
	})
	switch {
	case errors.Is(err, repository.ErrNotFound):
		respondError(w, r, http.StatusNotFound, "not_found", "recommendation was not found")
	case errors.Is(err, repository.ErrReviewHeld):
		respondError(w, r, 409, "review_snoozed", "This review is snoozed. Reopen the details to see its deadline.")
	case errors.Is(err, repository.ErrReviewConflict):
		respondError(w, r, http.StatusConflict, "review_conflict", "the recommendation has already been reviewed")
	case errors.Is(err, repository.ErrInvalidReview):
		respondError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
	case err != nil:
		server.repositoryFailure(w, r, "review recommendation", err)
	default:
		if snooze {
			respondJSON(w, http.StatusOK, reviewed)
			return
		}
		eventType := notify.RecommendationApproved
		if status == repository.ReviewRejected {
			eventType = notify.RecommendationRejected
		}
		server.notify(eventType, reviewed, principal.Username, request.Comment)
		respondJSON(w, http.StatusOK, reviewed)
	}
}

// recommendationStaleness validates live, Prometheus-backed advice immediately
// before approval. Caller-supplied calculations remain manually reviewable,
// but cannot silently claim that KubeRight verified their workload identity.
func (server *apiServer) recommendationStaleness(ctx context.Context, record repository.RecommendationRecord) (string, error) {
	if record.Source != repository.SourcePrometheus {
		return "", nil
	}
	provenance := record.Provenance
	if provenance.ExpiresAt == nil || provenance.WorkloadUID == "" || provenance.WorkloadGeneration <= 0 || provenance.SourceSpecFingerprint == "" {
		return "recommendation lacks verifiable live-workload provenance", nil
	}
	if record.Expired(server.now().UTC()) {
		return "recommendation observation window has expired", nil
	}
	resolver, ok := server.provider.(WorkloadResolver)
	if server.provider == nil || !ok {
		return "", errors.New("Kubernetes workload resolver is not configured")
	}
	spec, err := resolver.Workload(ctx, record.Namespace, record.Kind, record.Workload)
	if errors.Is(err, ErrWorkloadNotFound) || errors.Is(err, ErrWorkloadOutOfScope) {
		return "workload no longer resolves to the observed object", nil
	}
	if err != nil {
		return "", err
	}
	if spec.Cluster != record.Cluster || spec.UID != provenance.WorkloadUID {
		return "workload was recreated or moved to a different cluster", nil
	}
	if spec.Generation != provenance.WorkloadGeneration || spec.SourceSpecFingerprint != provenance.SourceSpecFingerprint {
		return "workload specification changed after analysis", nil
	}
	container, found := spec.Container(record.Container)
	if !found {
		return "container no longer exists in the workload", nil
	}
	if container.CPURequestMilli != record.CurrentCPURequestMilli || container.MemoryRequestBytes != record.CurrentMemoryRequestBytes ||
		container.CPULimitMilli != record.CurrentCPULimitMilli || container.MemoryLimitBytes != record.CurrentMemoryLimitBytes {
		return "container resources changed after analysis", nil
	}
	return "", nil
}

// notify forwards a lifecycle event to the configured integration, if any.
// Delivery is asynchronous and never fails the request.
func (server *apiServer) notify(eventType string, record repository.RecommendationRecord, actor, comment string) {
	if server.notifier == nil {
		return
	}
	server.notifier.Notify(notify.Event{
		Type: eventType, Timestamp: server.now().UTC(), Actor: actor, RecommendationID: record.ID,
		Cluster: record.Cluster, Namespace: record.Namespace, Kind: record.Kind, Workload: record.Workload, Container: record.Container,
		CurrentCPURequestMilli: record.CurrentCPURequestMilli, CPURequestMilli: record.CPURequestMilli,
		CurrentMemoryRequestBytes: record.CurrentMemoryRequestBytes, MemoryRequestBytes: record.MemoryRequestBytes,
		Risk: record.Risk, Confidence: record.Confidence, Comment: comment,
	})
}

// firstSampleTime anchors samples in time so recurring spikes can be
// reported as an hour of day.
func firstSampleTime(series usage.Series) *time.Time {
	if len(series.Points) == 0 {
		return nil
	}
	start := series.Points[0].Timestamp
	return &start
}

func timePointer(value time.Time) *time.Time {
	utc := value.UTC()
	return &utc
}

// observationStart is when the evidence begins: the window start, or the
// first sample when history starts later. A sample stands for the step that
// ends at it, so a workload whose only sample is the window's last step was
// observed for one step, not for no time at all.
func observationStart(history usage.History, window usage.Window) *time.Time {
	start := window.End.Add(-window.Duration)
	lastIntervalStart := window.End.Add(-window.Step)
	for _, series := range []usage.Series{history.CPU, history.Memory} {
		if len(series.Points) == 0 {
			continue
		}
		// Prometheus can return a sample evaluated exactly at the query end.
		// Treat it as the end of the final step interval so sparse history still
		// reaches the optimizer's data-quality hold instead of invalid provenance.
		sampleStart := series.Points[0].Timestamp
		if sampleStart.After(lastIntervalStart) {
			sampleStart = lastIntervalStart
		}
		if sampleStart.After(start) {
			start = sampleStart
		}
	}
	if earliest := window.End.Add(-window.Step); !start.Before(window.End) && window.Step > 0 {
		start = earliest
	}
	return timePointer(start)
}

// maxChangeHistorySteps bounds the change-history lookup to one day of
// one-minute samples per series.
const maxChangeHistorySteps = 1440

// changeHistoryWindow looks back at least as far as the cooldown. A change
// made before a short analysis window must still hold reductions, so the
// lookup covers the cooldown, with the step coarsened to keep it bounded.
// A coarser step only blurs when the change happened, by at most one step.
func changeHistoryWindow(window usage.Window, cooldown time.Duration) usage.Window {
	if cooldown <= window.Duration {
		return window
	}
	window.Duration = cooldown
	if window.Step <= 0 || cooldown/window.Step > maxChangeHistorySteps {
		window.Step = max(window.Step, (cooldown / maxChangeHistorySteps).Truncate(time.Second))
	}
	return window
}

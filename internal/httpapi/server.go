package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kuberight/kuberight/internal/config"
	"github.com/kuberight/kuberight/internal/forecast"
	"github.com/kuberight/kuberight/internal/gitops"
	"github.com/kuberight/kuberight/internal/notify"
	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/pricing"
	"github.com/kuberight/kuberight/internal/repository"
	"github.com/kuberight/kuberight/internal/usage"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

const apiGroup = "kuberight.io"

type Availability struct {
	Available bool   `json:"available"`
	Source    string `json:"source"`
	Reason    string `json:"reason,omitempty"`
}

type Reservation struct {
	Scope  string  `json:"scope"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpuMilli"`
	Memory float64 `json:"memoryBytes"`
	Pods   int64   `json:"pods"`
}
type CollectionResult struct {
	Reservations []Reservation
	Items        any
	Total        int
	Status       Availability
}

type CollectionProvider interface {
	List(context.Context, string, CollectionQuery) (CollectionResult, error)
	Ready(context.Context) error
}

type CollectionQuery struct {
	IncludeNodes bool
	InspectKind  string
	Shape        string
	Page         int
	PageSize     int
	Namespace    string
	Cluster      string
	Filter       string
	Sort         string
	Order        string
}

// UsageSource reads container usage history, normally from Prometheus.
type UsageSource interface {
	History(context.Context, usage.Subject, usage.Window) (usage.History, error)
	Events(context.Context, usage.Subject, usage.Window) (usage.Events, error)
	NamespaceUsage(ctx context.Context, namespaces []string, window time.Duration, end time.Time) (map[string]usage.NamespaceUsage, error)
	PodUsage(ctx context.Context, namespace string, window time.Duration, end time.Time) (map[string]usage.PodUsage, error)
	Signals(ctx context.Context, subject usage.Subject, window usage.Window, latency usage.LatencyTemplate) (usage.Signals, error)
	Rollouts(ctx context.Context, subject usage.Subject, start, end time.Time) ([]usage.Event, error)
	Hotspots(ctx context.Context, namespaces []string, window time.Duration, end time.Time) ([]usage.ContainerHotspot, error)
	Ready(context.Context) error
}

// Forecaster forecasts a usage series; the built-in engine implements it.
type Forecaster interface {
	Forecast(context.Context, forecast.Request) (forecast.Response, error)
	Ready(context.Context) error
}

type Dependencies struct {
	Identity   *Identity
	ProtectAPI bool
	Demo       bool
	Access     AccessController
	Repository repository.Store
	Provider   CollectionProvider
	Usage      UsageSource
	Forecaster Forecaster
	Notifier   notify.Notifier
	// Outbox is the durable webhook outbox when durable delivery is enabled;
	// it backs the notification list and replay endpoints.
	Outbox repository.NotificationOutbox
	// Pricer supplies per-namespace unit prices; nil uses the configured
	// prices for every namespace.
	Pricer pricing.Pricer
	// GitOps opens pull requests; nil builds the configured provider, if any.
	GitOps gitops.Provider
	Logger *slog.Logger
	Now    func() time.Time
}

type apiServer struct {
	identity         *Identity
	protectAPI, demo bool
	config           config.Config
	// coverage caches the metric-family probe for the status pages.
	coverageMu sync.Mutex
	coverage   []usage.MetricCoverage
	coverageAt time.Time
	access     AccessController
	repository repository.Store
	provider   CollectionProvider
	usage      UsageSource
	forecaster Forecaster
	notifier   notify.Notifier
	outbox     repository.NotificationOutbox
	pricer     pricing.Pricer
	gitops     gitops.Provider
	logger     *slog.Logger
	metrics    *apiMetrics
	now        func() time.Time
}

// unavailableAccess refuses every API request when the configuration could
// not be loaded, so the server never runs with settings it did not validate.
type unavailableAccess struct{ err error }

func (access unavailableAccess) Authenticate(context.Context, string) (Principal, error) {
	return Principal{}, newAccessError(http.StatusServiceUnavailable, "configuration_invalid", "the server configuration is invalid")
}
func (access unavailableAccess) Authorize(context.Context, Principal, AccessAttributes) error {
	return newAccessError(http.StatusServiceUnavailable, "configuration_invalid", "the server configuration is invalid")
}
func (access unavailableAccess) Ready(context.Context) error { return access.err }

// NewHandler builds the API and returns an error rather than silently starting
// with an invalid security configuration.
func NewHandler(cfg config.Config, dependencies Dependencies) (http.Handler, error) {
	server, err := newAPIServer(cfg, dependencies)
	if err != nil {
		return nil, err
	}
	return server.routes()
}

// newAPIServer validates the configuration and resolves defaults for every
// dependency the API and the background verifier share.
func newAPIServer(cfg config.Config, dependencies Dependencies) (*apiServer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg = cfg.Normalized()
	access := dependencies.Access
	if access == nil {
		access = openAccess{}
	}
	repo := dependencies.Repository
	if repo == nil {
		repo = repository.NewMemory(10_000)
	}
	logger := dependencies.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := dependencies.Now
	if now == nil {
		now = time.Now
	}
	pricer := dependencies.Pricer
	if pricer == nil {
		pricer = pricing.Static{CPUCoreHour: cfg.CostCPUCoreHour, MemoryGiBHour: cfg.CostMemoryGiBHour}
	}
	gitOps := dependencies.GitOps
	if gitOps == nil && cfg.GitOpsProvider != "" {
		var err error
		if gitOps, err = gitops.NewProvider(cfg.GitOpsProvider, cfg.GitOpsAPIURL(), cfg.GitOpsToken); err != nil {
			return nil, err
		}
	}
	server := &apiServer{
		config: cfg,
		access: access, identity: dependencies.Identity, protectAPI: dependencies.ProtectAPI, demo: dependencies.Demo,
		repository: repo,
		provider:   dependencies.Provider,
		usage:      dependencies.Usage,
		forecaster: dependencies.Forecaster,
		notifier:   dependencies.Notifier,
		outbox:     dependencies.Outbox,
		pricer:     pricer,
		gitops:     gitOps,
		logger:     logger,
		metrics:    newAPIMetrics(),
		now:        now,
	}
	return server, nil
}

// routes builds the mux and middleware chain.
func (server *apiServer) routes() (http.Handler, error) {
	cfg, logger := server.config, server.logger
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /readyz", server.ready)
	mux.HandleFunc("GET /metrics", server.prometheusMetrics)
	mux.HandleFunc("GET /api/v1/version", server.version)
	mux.HandleFunc("GET /api/v1/overview", server.overview)
	mux.HandleFunc("GET /api/v1/recommendations", server.listRecommendations)
	mux.HandleFunc("POST /api/v1/recommendations", server.calculateRecommendation)
	mux.HandleFunc("POST /api/v1/recommendations:calculate", server.calculateRecommendation)
	mux.HandleFunc("POST /api/v1/recommendations:generate", server.generateRecommendation)
	mux.HandleFunc("GET /api/v1/recommendations/{id}", server.getRecommendation)
	mux.HandleFunc("POST /api/v1/recommendations/{id}/review", server.reviewRecommendation)
	mux.HandleFunc("POST /api/v1/recommendations/{id}/pull-request", server.openPullRequest)
	mux.HandleFunc("GET /api/v1/approvals", server.approvals)
	mux.HandleFunc("GET /api/v1/metrics/history", server.metricsHistory)
	mux.HandleFunc("GET /api/v1/attribution", server.attributionDiagnostics)
	mux.HandleFunc("GET /api/v1/forecasts", server.forecastStatus)
	mux.HandleFunc("POST /api/v1/forecasts", server.createForecast)
	mux.HandleFunc("GET /api/v1/savings", server.savings)
	mux.HandleFunc("GET /api/v1/efficiency", server.efficiency)
	mux.HandleFunc("GET /api/v1/efficiency/workloads", server.workloadEfficiency)
	mux.HandleFunc("GET /api/v1/capacity", server.capacity)
	mux.HandleFunc("GET /api/v1/hotspots", server.hotspots)
	mux.HandleFunc("GET /api/v1/metrics/signals", server.signals)
	mux.HandleFunc("GET /api/v1/correlation", server.correlationAnalysis)
	mux.HandleFunc("GET /api/v1/recommendations/{id}/verification", server.recommendationVerification)
	mux.HandleFunc("POST /api/v1/recommendations/{id}/verification:refresh", server.refreshRecommendationVerification)
	mux.HandleFunc("GET /api/v1/automation", server.automationStatus)
	mux.HandleFunc("POST /api/v1/automation:run", server.runAutomation)
	mux.HandleFunc("GET /api/v1/policies", server.listPolicies)
	mux.HandleFunc("POST /api/v1/policies", server.createPolicy)
	mux.HandleFunc("POST /api/v1/policies:resolve", server.resolvePolicy)
	mux.HandleFunc("GET /api/v1/policies/{id}", server.getPolicy)
	mux.HandleFunc("PUT /api/v1/policies/{id}", server.updatePolicy)
	mux.HandleFunc("DELETE /api/v1/policies/{id}", server.deletePolicy)
	mux.HandleFunc("GET /api/v1/fleet/schedules", server.listFleetSchedules)
	mux.HandleFunc("POST /api/v1/fleet/schedules", server.createFleetSchedule)
	mux.HandleFunc("GET /api/v1/fleet/schedules/{id}", server.getFleetSchedule)
	mux.HandleFunc("PUT /api/v1/fleet/schedules/{id}", server.updateFleetSchedule)
	mux.HandleFunc("DELETE /api/v1/fleet/schedules/{id}", server.deleteFleetSchedule)
	mux.HandleFunc("GET /api/v1/fleet/scans", server.listFleetScans)
	mux.HandleFunc("POST /api/v1/fleet/scans", server.createFleetScan)
	mux.HandleFunc("GET /api/v1/fleet/scans/{id}", server.getFleetScan)
	mux.HandleFunc("POST /api/v1/fleet/scans/{id}/cancel", server.cancelFleetScan)
	mux.HandleFunc("POST /api/v1/fleet/scans/{id}/resume", server.resumeFleetScan)
	mux.HandleFunc("GET /api/v1/audit", server.audit)
	mux.HandleFunc("GET /api/v1/notifications", server.listNotifications)
	mux.HandleFunc("POST /api/v1/notifications/{id}/replay", server.replayNotification)
	mux.HandleFunc("GET /api/v1/settings/integrations", server.integrations)
	for _, resource := range []string{"clusters", "namespaces", "workloads", "autoscalers", "diagnostics", "gitops/changes"} {
		resource := resource
		mux.HandleFunc("GET /api/v1/"+resource, func(w http.ResponseWriter, r *http.Request) {
			server.collection(w, r, resource)
		})
	}
	if cfg.WebRoot != "" {
		spa, err := newSPAHandler(cfg.WebRoot, cfg.BasePath)
		if err != nil {
			return nil, err
		}
		if server.protectAPI {
			h := spa.(*spaHandler)
			h.index = []byte(strings.Replace(string(h.index), "<head>", "<head><meta name=kr-session content=enabled>", 1))
		}
		mux.Handle("/", spa)
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			respondError(w, r, http.StatusNotFound, "not_found", "the requested resource was not found")
		})
	}

	var handler http.Handler = mux
	if server.protectAPI {
		handler = server.identity.guard(handler, server.demo)
	} else {
		handler = server.withAuthentication(handler)
	}
	handler = server.withRequestLimits(handler)
	handler = withRecovery(handler, logger)
	handler = withTelemetry(handler, logger, server.metrics)
	handler = withSecurityHeaders(handler)
	handler = withRequestID(handler)
	// Outermost, so every layer sees the path without the URL prefix.
	handler = withBasePath(handler, cfg.BasePath)
	return handler, nil
}

// Handler preserves the original package entry point for embedders. Invalid
// configuration remains observable via /readyz and fails closed for all APIs.
func Handler() http.Handler {
	cfg, err := config.Load()
	if err == nil {
		if handler, handlerErr := NewHandler(cfg, Dependencies{}); handlerErr == nil {
			return handler
		} else {
			err = handlerErr
		}
	}
	fallback := fallbackConfig()
	handler, _ := NewHandler(fallback, Dependencies{Access: unavailableAccess{err: err}})
	return handler
}

func fallbackConfig() config.Config {
	return config.Config{
		ListenAddress:     ":8080",
		OperationMode:     config.ModeRecommend,
		MaxBodyBytes:      1 << 20,
		RequestTimeout:    15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		ShutdownTimeout:   20 * time.Second,
		ClusterID:         "local",
	}
}

func NewHTTPServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
	}
}

// Server preserves the original constructor while new code should use
// NewHTTPServer with a fully validated Config.
func Server(address string) *http.Server {
	cfg := fallbackConfig()
	cfg.ListenAddress = address
	return NewHTTPServer(cfg, Handler())
}

func (server *apiServer) withRequestLimits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > server.config.MaxBodyBytes {
			respondError(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds the configured limit")
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, server.config.MaxBodyBytes)
		}
		ctx, cancel := context.WithTimeout(r.Context(), server.config.RequestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isPublicPath(path string) bool {
	return path == "/healthz" || path == "/readyz" || path == "/metrics" || !strings.HasPrefix(path, "/api/")
}

func (server *apiServer) withAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		// There is no sign-in: openAccess gives every request the anonymous
		// identity whatever headers it carries.
		principal, err := server.access.Authenticate(r.Context(), bearerToken(r.Header.Get("Authorization")))
		if err != nil {
			status, code, message := accessErrorDetails(err)
			respondError(w, r, status, code, message)
			return
		}
		recordTelemetrySubject(r.Context(), principal.Username)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, principal)))
	})
}

func (server *apiServer) authorize(w http.ResponseWriter, r *http.Request, attributes AccessAttributes) bool {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		principal = anonymousPrincipal
	}
	if attributes.APIGroup == "" {
		attributes.APIGroup = apiGroup
	}
	if err := server.access.Authorize(r.Context(), principal, attributes); err != nil {
		status, code, message := accessErrorDetails(err)
		respondError(w, r, status, code, message)
		return false
	}
	return true
}

func parsePagination(r *http.Request) (int, int, error) {
	page, pageSize := 1, 50
	var err error
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			return 0, 0, errors.New("page must be an integer between 1 and 1000000")
		}
	}
	if raw := r.URL.Query().Get("pageSize"); raw != "" {
		pageSize, err = strconv.Atoi(raw)
		if err != nil || pageSize < 1 || pageSize > 200 {
			return 0, 0, errors.New("pageSize must be an integer between 1 and 200")
		}
	}
	return page, pageSize, nil
}

func resourceName(resource string) string {
	return strings.ReplaceAll(resource, "/", "-")
}

func (server *apiServer) prometheusMetrics(w http.ResponseWriter, r *http.Request) {
	server.metrics.render(w)
	server.renderVerificationMetrics(r.Context(), w)
	server.renderIntegrationMetrics(r.Context(), w)
}

func (server *apiServer) health(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

func (server *apiServer) ready(w http.ResponseWriter, r *http.Request) {
	// The default kubelet probe has a five-second timeout. Bound the entire
	// dependency chain, including a pool reconnect and optional integrations,
	// while preserving any earlier cancellation from the caller.
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	// "authentication" is kept for clients of earlier releases, which require
	// it; KubeRight has no sign-in, so it mirrors the configuration check.
	checks := map[string]string{"configuration": "ready", "authentication": "ready"}
	ready := true
	if err := server.access.Ready(ctx); err != nil {
		checks["configuration"], checks["authentication"] = "invalid", "unavailable"
		ready = false
	}
	if server.provider != nil {
		if err := server.provider.Ready(ctx); err != nil {
			checks["dataProvider"] = "unavailable"
			ready = false
		} else {
			checks["dataProvider"] = "ready"
		}
	} else {
		checks["dataProvider"] = "not_configured"
	}
	// The store holds recommendation and audit state, so it is critical.
	if err := server.repository.Ready(ctx); err != nil {
		checks["repository"] = "unavailable"
		ready = false
	} else {
		checks["repository"] = "ready"
	}
	// Prometheus and forecasting are optional enrichments. Their outages
	// degrade individual features but do not remove the API from service.
	checks["usageMetrics"] = optionalCheck(ctx, server.usage)
	checks["forecasting"] = optionalCheck(ctx, server.forecaster)
	status := http.StatusOK
	state := "ready"
	if !ready {
		status = http.StatusServiceUnavailable
		state = "not_ready"
	}
	respondJSON(w, status, map[string]any{"status": state, "checks": checks})
}

type readinessChecker interface{ Ready(context.Context) error }

func optionalCheck(ctx context.Context, dependency readinessChecker) string {
	if dependency == nil {
		return "not_configured"
	}
	if err := dependency.Ready(ctx); err != nil {
		return "degraded"
	}
	return "ready"
}

func (server *apiServer) version(w http.ResponseWriter, r *http.Request) {
	if !server.authorize(w, r, AccessAttributes{Verb: "get", Resource: "version"}) {
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"version": Version, "commit": Commit, "buildDate": BuildDate, "mode": server.config.OperationMode, "gitWrites": !server.demo && server.config.OperationMode == config.ModeApproval && server.gitops != nil, "scope": server.config.InventoryNamespace,
		"recommendationStepSeconds": server.config.RecommendationStep.Seconds(), "maxQueryPoints": config.MaximumQueryPoints,
	})
}

func (server *apiServer) policies(w http.ResponseWriter, r *http.Request) {
	if !server.authorize(w, r, AccessAttributes{Verb: "list", Resource: "policies"}) {
		return
	}
	profiles := optimizer.Profiles()
	items := make([]map[string]any, 0, len(profiles))
	for _, profile := range profiles {
		items = append(items, map[string]any{
			"name": profile.Name, "builtIn": true, "default": profile.Name == "balanced",
			"description": profile.Description, "policy": profile.Policy,
		})
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"pagination": map[string]int{"page": 1, "pageSize": 50, "total": len(items)},
		"status":     Availability{Available: true, Source: "built_in_policy"},
	})
}

func (server *apiServer) audit(w http.ResponseWriter, r *http.Request) {
	page, pageSize, err := parsePagination(r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "list", Resource: "audit"}) {
		return
	}
	result, err := server.repository.SearchAuditEvents(r.Context(), page, pageSize, r.URL.Query().Get("filter"))
	if err != nil {
		server.repositoryFailure(w, r, "list audit events", err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"items": result.Items, "pagination": map[string]int{"page": page, "pageSize": pageSize, "total": result.Total},
		"status": Availability{Available: true, Source: server.repository.Kind() + "_audit"},
	})
}

func (server *apiServer) collection(w http.ResponseWriter, r *http.Request, resource string) {
	page, pageSize, err := parsePagination(r)
	if err != nil {
		respondError(w, r, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	query := CollectionQuery{
		InspectKind: r.URL.Query().Get("inspectKind"), Shape: r.URL.Query().Get("shape"), Page: page, PageSize: pageSize, Namespace: r.URL.Query().Get("namespace"), Cluster: r.URL.Query().Get("cluster"),
		Filter: r.URL.Query().Get("filter"), Sort: r.URL.Query().Get("sort"), Order: r.URL.Query().Get("order"),
	}
	if query.Order != "" && query.Order != "asc" && query.Order != "desc" {
		respondError(w, r, http.StatusBadRequest, "invalid_sort", "order must be asc or desc")
		return
	}
	if !server.authorize(w, r, AccessAttributes{Verb: "list", Resource: resourceName(resource), Namespace: query.Namespace}) {
		return
	}
	if server.provider == nil {
		respondJSON(w, http.StatusOK, map[string]any{
			"items": []any{}, "pagination": map[string]int{"page": page, "pageSize": pageSize, "total": 0},
			"status": Availability{Available: false, Source: resourceName(resource), Reason: "data provider is not configured"},
		})
		return
	}
	if resource == "workloads" && query.InspectKind != "" && query.Namespace != "" && server.config.InventoryNamespace == "" {
		query.IncludeNodes = server.allowed(r, AccessAttributes{Verb: "list", Resource: "clusters"}) && server.allowed(r, AccessAttributes{Verb: "list", Resource: "workloads"})
	}
	result, err := server.provider.List(r.Context(), resource, query)
	if err != nil {
		server.logger.Error("data provider request failed", "request_id", requestIDFromContext(r.Context()), "resource", resource, "error", err)
		respondError(w, r, http.StatusServiceUnavailable, "dependency_unavailable", "the data provider is unavailable")
		return
	}
	if rows, ok := result.Items.([]map[string]any); ok && resource == "workloads" && query.InspectKind != "" && query.Namespace != "" && len(rows) == 1 {
		if src, ok := server.usage.(interface {
			NodeDemand(context.Context) map[string]map[string]float64
		}); ok && query.IncludeNodes && rows[0]["nodes"] != nil && server.allowed(r, AccessAttributes{Verb: "list", Resource: "metrics-history"}) {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			rows[0]["nodeDemand"] = src.NodeDemand(ctx)
			cancel()
		}
		prices := server.pricer.Prices(r.Context(), query.Namespace)
		rows[0]["rates"] = map[string]any{"cpu": prices.CPUCoreHour, "memory": prices.MemoryGiBHour, "currency": server.config.CostCurrency, "hours": server.modelHours(), "source": prices.Source}
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"items": result.Items, "pagination": map[string]int{"page": page, "pageSize": pageSize, "total": result.Total}, "status": result.Status, "reservations": result.Reservations,
	})
}

// JSONLogger returns a production-safe structured logger for the executable.
func JSONLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

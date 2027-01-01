// Package optimizer implements deterministic, explainable resource recommendations.
// It never mutates Kubernetes resources.
package optimizer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	// MissingCPUThrottlingIssue identifies incomplete CFS coverage for a
	// limited container in both live and caller-supplied attribution.
	MissingCPUThrottlingIssue = "CPU throttling could not be verified for every limited replica"

	maxSamples     = 100_000
	maxCPUMilli    = int64(1_000_000_000)
	maxMemoryBytes = int64(math.MaxInt64 / 4)
	// MaxPolicyMemoryBytes (1 PiB) is the largest policy memory bound. It is
	// exact in a JSON number read by a browser, unlike maxMemoryBytes, so a
	// policy edited in the dashboard keeps its value.
	MaxPolicyMemoryBytes = int64(1 << 50)
)

// AlgorithmVersion changes whenever recommendation semantics change in a way
// that can produce materially different values from the same observations.
// It is stored with every recommendation so decisions remain reproducible.
// v2 adds dynamic safety margins, quantity rounding, forecast-aware sizing,
// QoS protection, LimitRange adjustment, and the assessment verdict.
// v3 isolates historical sizing from full-window evidence and protects
// brief severe throttling, recurring spikes and incomplete observations.
const AlgorithmVersion = "kuberight-optimizer/v3"

type AutoscalingContext struct {
	HPAUtilizationBased bool `json:"hpaUtilizationBased,omitempty"`
	VPAControlsCPU      bool `json:"vpaControlsCpu,omitempty"`
	VPAControlsMemory   bool `json:"vpaControlsMemory,omitempty"`
	KEDAEnabled         bool `json:"kedaEnabled,omitempty"`
}

type Policy struct {
	CPUSafetyMargin       float64 `json:"cpuSafetyMargin"`
	MemorySafetyMargin    float64 `json:"memorySafetyMargin"`
	LimitSafetyMargin     float64 `json:"limitSafetyMargin"`
	MinimumCPUMilli       int64   `json:"minimumCpuMilli"`
	MinimumMemoryBytes    int64   `json:"minimumMemoryBytes"`
	MaximumCPUMilli       int64   `json:"maximumCpuMilli"`
	MaximumMemoryBytes    int64   `json:"maximumMemoryBytes"`
	MaximumReduction      float64 `json:"maximumReduction"`
	MinimumSamples        int     `json:"minimumSamples"`
	HighConfidenceSamples int     `json:"highConfidenceSamples"`
	// CPUPercentile and MemoryPercentile select the usage statistic that
	// requests are sized from: 0.9, 0.95, 0.99, or 1 for the observed
	// maximum. Zero selects the defaults, 0.95 and 0.99, so policies stored
	// before these fields existed keep their original behavior.
	CPUPercentile    float64 `json:"cpuPercentile,omitempty"`
	MemoryPercentile float64 `json:"memoryPercentile,omitempty"`
	// TrendHorizonDays is how far a significant rising trend is projected when
	// sizing, from 1 to 30 days. Zero selects 7.
	TrendHorizonDays int `json:"trendHorizonDays,omitempty"`
	// CPULimitStrategy is "adjust" (default), which keeps an existing CPU limit
	// sized above observed peaks, or "remove", which recommends removing CPU
	// limits so requests alone govern CPU share and throttling cannot occur.
	CPULimitStrategy string `json:"cpuLimitStrategy,omitempty"`
	// MinimumChangeRatio suppresses changes smaller than this share of the
	// current value, from 0.01 to 0.5 (hysteresis). Zero selects 0.05.
	MinimumChangeRatio float64 `json:"minimumChangeRatio,omitempty"`
	// CooldownHours holds reductions for this long after the container's
	// requests or limits last changed, from 1 to 720. Zero selects 24.
	CooldownHours int `json:"cooldownHours,omitempty"`
	// RequiredObservations is how many consistent recommendations, including
	// this one and at least an hour apart, must agree on a reduction before
	// it is offered, from 1 to 5. Zero selects 1.
	RequiredObservations int `json:"requiredObservations,omitempty"`
}

// CPU limit strategies.
const (
	CPULimitAdjust = "adjust"
	CPULimitRemove = "remove"
)

const (
	defaultCPUPercentile    = 0.95
	defaultMemoryPercentile = 0.99
	// throttlingThreshold is the share of CFS periods in which a container
	// was throttled above which CPU is treated as constrained, not idle.
	throttlingThreshold       = 0.05
	severeThrottlingThreshold = 0.25
	// Peak thresholds apply to the P95 of per-interval throttling.
	peakThrottlingThreshold       = 0.25
	severePeakThrottlingThreshold = 0.5
	// Usage at or above this share of the CPU limit is treated as capped.
	pinnedLimitFraction = 0.95
	// Pressure stall information (PSI) is the share of time a container's
	// tasks waited for a resource. It exposes contention that usage and CFS
	// throttling miss: a container without a CPU limit, or on a saturated
	// node, can wait for CPU while its usage looks low.
	cpuPressureThreshold        = 0.05
	cpuPressurePeakThreshold    = 0.10
	severeCPUPressureThreshold  = 0.20
	memoryPressurePeakThreshold = 0.05
	// CPU limits keep this headroom above the largest observed spike.
	cpuLimitPeakHeadroom = 0.10
)

func DefaultPolicy() Policy {
	return Policy{
		CPUSafetyMargin:       0.30,
		MemorySafetyMargin:    0.25,
		LimitSafetyMargin:     0.50,
		MinimumCPUMilli:       50,
		MinimumMemoryBytes:    64 * 1024 * 1024,
		MaximumCPUMilli:       maxCPUMilli,
		MaximumMemoryBytes:    MaxPolicyMemoryBytes,
		MaximumReduction:      0.20,
		MinimumSamples:        30,
		HighConfidenceSamples: 500,
		CPUPercentile:         defaultCPUPercentile,
		MemoryPercentile:      defaultMemoryPercentile,
		TrendHorizonDays:      defaultTrendHorizonDays,
		CPULimitStrategy:      CPULimitAdjust,
		MinimumChangeRatio:    defaultMinimumChangeRatio,
		CooldownHours:         defaultCooldownHours,
		RequiredObservations:  defaultRequiredObservations,
	}
}

// Profile is a named, built-in policy.
type Profile struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Policy      Policy `json:"policy"`
}

// Profiles returns the built-in policies, most cautious first.
func Profiles() []Profile {
	conservative := DefaultPolicy()
	conservative.CPUPercentile, conservative.MemoryPercentile = 0.99, 1
	conservative.CPUSafetyMargin, conservative.MemorySafetyMargin, conservative.LimitSafetyMargin = 0.40, 0.30, 0.75
	conservative.MaximumReduction = 0.10
	conservative.MinimumSamples, conservative.HighConfidenceSamples = 60, 1000
	conservative.MinimumChangeRatio, conservative.CooldownHours, conservative.RequiredObservations = 0.10, 48, 2

	aggressive := DefaultPolicy()
	aggressive.CPUPercentile, aggressive.MemoryPercentile = 0.90, 0.99
	aggressive.CPUSafetyMargin, aggressive.MemorySafetyMargin, aggressive.LimitSafetyMargin = 0.15, 0.15, 0.30
	aggressive.MaximumReduction = 0.40
	aggressive.MinimumChangeRatio, aggressive.CooldownHours = 0.03, 12

	return []Profile{
		{Name: "conservative", Description: "P99 CPU and peak memory with wide margins; at most 10% reduction per change, confirmed by two observations, with a 48h cooldown. For latency-critical or stateful services.", Policy: conservative},
		{Name: "balanced", Description: "P95 CPU and P99 memory with moderate margins; at most 20% reduction per change. The default.", Policy: DefaultPolicy()},
		{Name: "aggressive", Description: "P90 CPU and P99 memory with narrow margins; up to 40% reduction per change. For batch, development, and cost-sensitive workloads.", Policy: aggressive},
	}
}

// ProfileByName returns a built-in policy.
func ProfileByName(name string) (Policy, bool) {
	for _, profile := range Profiles() {
		if profile.Name == name {
			return profile.Policy, true
		}
	}
	return Policy{}, false
}

func normalizePolicy(policy Policy) Policy {
	if policy.CPUPercentile == 0 {
		policy.CPUPercentile = defaultCPUPercentile
	}
	if policy.MemoryPercentile == 0 {
		policy.MemoryPercentile = defaultMemoryPercentile
	}
	if policy.TrendHorizonDays == 0 {
		policy.TrendHorizonDays = defaultTrendHorizonDays
	}
	if policy.CPULimitStrategy == "" {
		policy.CPULimitStrategy = CPULimitAdjust
	}
	if policy.MinimumChangeRatio == 0 {
		policy.MinimumChangeRatio = defaultMinimumChangeRatio
	}
	if policy.CooldownHours == 0 {
		policy.CooldownHours = defaultCooldownHours
	}
	if policy.RequiredObservations == 0 {
		policy.RequiredObservations = defaultRequiredObservations
	}
	return policy
}

func validPercentile(value float64) bool {
	return value == 0.9 || value == 0.95 || value == 0.99 || value == 1
}

// at returns the statistic for a supported percentile.
func (stats Percentiles) at(q float64) float64 {
	switch q {
	case 0.9:
		return stats.P90
	case 0.95:
		return stats.P95
	case 0.99:
		return stats.P99
	default:
		return stats.Max
	}
}

func percentileLabel(q float64) string {
	if q == 1 {
		return "peak"
	}
	return fmt.Sprintf("P%g", q*100)
}

type Input struct {
	Cluster                        string    `json:"cluster,omitempty"`
	Namespace                      string    `json:"namespace"`
	Kind                           string    `json:"kind,omitempty"`
	Workload                       string    `json:"workload"`
	Container                      string    `json:"container"`
	Criticality                    string    `json:"criticality,omitempty"`
	CPURequestsMilli               int64     `json:"cpuRequestMilli"`
	MemoryRequestsBytes            int64     `json:"memoryRequestBytes"`
	CPULimitMilli                  int64     `json:"cpuLimitMilli,omitempty"`
	MemoryLimitBytes               int64     `json:"memoryLimitBytes,omitempty"`
	CPUSamplesMilli                []float64 `json:"cpuSamplesMilli"`
	MemorySamplesBytes             []float64 `json:"memorySamplesBytes"`
	SampleIntervalSeconds          int64     `json:"sampleIntervalSeconds,omitempty"`
	ObservedContainerRestarts      int64     `json:"observedContainerRestarts,omitempty"`
	ObservedOOMKills               int64     `json:"observedOomKills,omitempty"`
	ObservedOOMAvailable           bool      `json:"observedOomAvailable,omitempty"`
	ObservedCPUThrottlingAvailable bool      `json:"observedCpuThrottlingAvailable,omitempty"`
	// ObservedCPUThrottlingRatio is the share of CFS scheduling periods in
	// which the container was throttled, from 0 to 1. Usage samples average
	// away sub-second bursts; throttling exposes them.
	ObservedCPUThrottlingRatio float64 `json:"observedCpuThrottlingRatio,omitempty"`
	// ObservedCPUThrottlingPeakRatio is the P95 of per-interval throttling, so
	// throttling concentrated in peak hours is not averaged away.
	ObservedCPUThrottlingPeakRatio float64 `json:"observedCpuThrottlingPeakRatio,omitempty"`
	// ObservedCPUThrottlingMaxRatio retains short, severe intervals that
	// disappear from both the period-weighted share and the P95.
	ObservedCPUThrottlingMaxRatio float64 `json:"observedCpuThrottlingMaxRatio,omitempty"`
	// ObservedCPUPressureRatio is the mean share of time the container's
	// tasks waited for CPU (PSI "some"), and the peak ratio its P95 over
	// intervals. Availability is separate from the ratios so a missing PSI
	// series is never presented as a measured healthy zero.
	ObservedCPUPressureRatio        float64 `json:"observedCpuPressureRatio,omitempty"`
	ObservedCPUPressurePeakRatio    float64 `json:"observedCpuPressurePeakRatio,omitempty"`
	ObservedCPUPressureAvailable    bool    `json:"observedCpuPressureAvailable,omitempty"`
	ObservedMemoryPressureAvailable bool    `json:"observedMemoryPressureAvailable,omitempty"`
	ObservedMemoryPressurePeakRatio float64 `json:"observedMemoryPressurePeakRatio,omitempty"`
	// SamplesStartTime anchors the samples in time so recurring spikes can be
	// reported as an hour of day.
	SamplesStartTime *time.Time `json:"samplesStartTime,omitempty"`
	// Replicas is the desired replica count, used only for cost estimates.
	Replicas int32 `json:"replicas,omitempty"`
	// DataQualityIssues are problems found by the metric source. Any issue
	// blocks reductions, exactly as insufficient sample coverage does.
	DataQualityIssues []string `json:"dataQualityIssues,omitempty"`
	// ReplicaCoverage is evidence that every expected replica was represented
	// by exact pod-UID metrics. It is optional for the low-level calculate API
	// and always populated by live Kubernetes/Prometheus generation.
	ReplicaCoverage *ReplicaCoverage   `json:"replicaCoverage,omitempty"`
	Autoscaling     AutoscalingContext `json:"autoscaling,omitempty"`
	Policy          *Policy            `json:"policy,omitempty"`
	// Provenance binds a recommendation to the workload and observations from
	// which it was calculated. It is optional for the low-level calculate API;
	// live Prometheus generation always supplies it.
	Provenance Provenance `json:"provenance,omitempty"`
	// Pod, NamespacePolicy, Nodes, HPA, and Forecast are optional context for
	// the assessment's QoS, LimitRange, ResourceQuota, scheduling, autoscaler,
	// and forecast checks. Absent context is reported as unknown, not passed.
	Pod             *PodContext      `json:"pod,omitempty"`
	NamespacePolicy *NamespacePolicy `json:"namespacePolicy,omitempty"`
	Nodes           []NodeShape      `json:"nodes,omitempty"`
	HPA             *HPAContext      `json:"hpa,omitempty"`
	Forecast        *ForecastContext `json:"forecast,omitempty"`
	// RecentRollout shortens the validity period because usage after a
	// rollout is still settling.
	RecentRollout bool `json:"recentRollout,omitempty"`
	// LastResourceChangeAt is when the container's requests or limits last
	// changed; reductions are held during the policy cooldown after it.
	LastResourceChangeAt *time.Time `json:"lastResourceChangeAt,omitempty"`
	// Runtime describes a managed runtime such as a JVM whose memory use
	// follows heap configuration rather than live data.
	Runtime *RuntimeContext `json:"runtime,omitempty"`
	// PriorRecommendations are earlier recommendations for the container,
	// used for oscillation and confirmation checks.
	PriorRecommendations []PriorRecommendation `json:"priorRecommendations,omitempty"`
	// skipAssessment avoids recursion when the held-back test re-sizes.
	skipAssessment bool
	// skipCandidates avoids recursion when a candidate profile re-sizes.
	skipCandidates bool
}

// Older standalone callers provided a positive signal without an availability
// flag. For attributed telemetry only the source can certify completeness.
func (input Input) throttlingAvailable() bool {
	return input.ObservedCPUThrottlingAvailable || input.ReplicaCoverage == nil && (input.ObservedCPUThrottlingRatio > 0 || input.ObservedCPUThrottlingPeakRatio > 0 || input.ObservedCPUThrottlingMaxRatio > 0)
}

func (input Input) cpuPressureAvailable() bool {
	return input.ObservedCPUPressureAvailable || input.ReplicaCoverage == nil && (input.ObservedCPUPressureRatio > 0 || input.ObservedCPUPressurePeakRatio > 0)
}

func (input Input) memoryPressureAvailable() bool {
	return input.ObservedMemoryPressureAvailable || input.ReplicaCoverage == nil && input.ObservedMemoryPressurePeakRatio > 0
}

func (input Input) throttled() bool {
	return input.ObservedCPUThrottlingRatio >= throttlingThreshold || input.ObservedCPUThrottlingPeakRatio >= peakThrottlingThreshold || input.ObservedCPUThrottlingMaxRatio >= severePeakThrottlingThreshold
}

// A single throttled interval protects CPU, but does not establish a
// sustained change in the amount of work the container can process.
func (input Input) severeCPUConstraint() bool {
	return input.ObservedCPUThrottlingRatio >= severeThrottlingThreshold ||
		input.ObservedCPUThrottlingPeakRatio >= severePeakThrottlingThreshold ||
		input.ObservedCPUPressureRatio >= severeCPUPressureThreshold
}

// Provenance makes a recommendation reproducible and allows consumers to
// reject advice after its workload or observation window has changed.
type Provenance struct {
	WorkloadUID             string     `json:"workloadUid,omitempty"`
	WorkloadGeneration      int64      `json:"workloadGeneration,omitempty"`
	WorkloadResourceVersion string     `json:"workloadResourceVersion,omitempty"`
	SourceSpecFingerprint   string     `json:"sourceSpecFingerprint,omitempty"`
	ObservationStart        *time.Time `json:"observationStart,omitempty"`
	ObservationEnd          *time.Time `json:"observationEnd,omitempty"`
	QueryFingerprint        string     `json:"queryFingerprint,omitempty"`
	PolicyFingerprint       string     `json:"policyFingerprint,omitempty"`
	OptimizerVersion        string     `json:"optimizerVersion,omitempty"`
	ExpiresAt               *time.Time `json:"expiresAt,omitempty"`
}

type Percentiles struct {
	P50 float64 `json:"p50"`
	P90 float64 `json:"p90"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

type DataQuality struct {
	CPUSampleCount    int              `json:"cpuSampleCount"`
	MemorySampleCount int              `json:"memorySampleCount"`
	MinimumRequired   int              `json:"minimumRequired"`
	Sufficient        bool             `json:"sufficient"`
	Issues            []string         `json:"issues"`
	ReplicaCoverage   *ReplicaCoverage `json:"replicaCoverage,omitempty"`
}

// ReplicaQuality is the per-pod completeness retained with a recommendation.
// Raw samples stay in the metric history; this compact evidence is durable.
type ReplicaQuality struct {
	Pod            string  `json:"pod"`
	UID            string  `json:"uid"`
	Phase          string  `json:"phase,omitempty"`
	Revision       string  `json:"revision,omitempty"`
	Live           bool    `json:"live,omitempty"`
	Active         bool    `json:"active"`
	CPUCoverage    float64 `json:"cpuCoverage"`
	MemoryCoverage float64 `json:"memoryCoverage"`
}

// CoverageBucket is one slice of the replica coverage timeline; replica
// counts are averages over the bucket's active steps.
type CoverageBucket struct {
	Start                  time.Time `json:"start"`
	End                    time.Time `json:"end"`
	ExpectedReplicas       float64   `json:"expectedReplicas"`
	CPUObservedReplicas    float64   `json:"cpuObservedReplicas"`
	MemoryObservedReplicas float64   `json:"memoryObservedReplicas"`
	PopulationKnown        float64   `json:"populationKnown"`
	ActiveSteps            int       `json:"activeSteps"`
}

// ReplicaCoverage records population, temporal coverage, and imbalance for
// the exact pod UIDs used to calculate a recommendation.
type ReplicaCoverage struct {
	// Attribution is "historical" when the pod population was reconstructed
	// for every step, or "live-pods" when only current pods were used.
	Attribution             string     `json:"attribution,omitempty"`
	EffectiveStart          *time.Time `json:"effectiveStart,omitempty"`
	PeakExpectedReplicas    int32      `json:"peakExpectedReplicas,omitempty"`
	MinimumExpectedReplicas int32      `json:"minimumExpectedReplicas,omitempty"`
	Revisions               int        `json:"revisions,omitempty"`
	ScalingEvents           int        `json:"scalingEvents,omitempty"`
	// ExpectedReplicaHistoryCoverage is the share of active steps with a
	// recorded desired replica count; IdentityCoverage is the share of
	// expected replica-time backed by an attributed running pod.
	ExpectedReplicaHistoryCoverage float64          `json:"expectedReplicaHistoryCoverage,omitempty"`
	IdentityCoverage               float64          `json:"identityCoverage,omitempty"`
	ActiveSteps                    int              `json:"activeSteps,omitempty"`
	ScaledToZeroSteps              int              `json:"scaledToZeroSteps,omitempty"`
	AmbiguousSteps                 int              `json:"ambiguousSteps,omitempty"`
	UnattributedSteps              int              `json:"unattributedSteps,omitempty"`
	Timeline                       []CoverageBucket `json:"timeline,omitempty"`
	ExpectedReplicas               int32            `json:"expectedReplicas"`
	DiscoveredReplicas             int              `json:"discoveredReplicas"`
	ObservedReplicas               int              `json:"observedReplicas"`
	MissingReplicas                int              `json:"missingReplicas"`
	ActiveReplicas                 int              `json:"activeReplicas"`
	TerminatedReplicas             int              `json:"terminatedReplicas"`
	CPUObservedReplicas            int              `json:"cpuObservedReplicas"`
	MemoryObservedReplicas         int              `json:"memoryObservedReplicas"`
	CPUReplicaCoverage             float64          `json:"cpuReplicaCoverage"`
	MemoryReplicaCoverage          float64          `json:"memoryReplicaCoverage"`
	CPUTemporalCoverage            float64          `json:"cpuTemporalCoverage"`
	MemoryTemporalCoverage         float64          `json:"memoryTemporalCoverage"`
	CPUImbalanceRatio              float64          `json:"cpuImbalanceRatio,omitempty"`
	MemoryImbalanceRatio           float64          `json:"memoryImbalanceRatio,omitempty"`
	Complete                       bool             `json:"complete"`
	Replicas                       []ReplicaQuality `json:"replicas,omitempty"`
}

type Recommendation struct {
	NativeSidecar             bool        `json:"nativeSidecar,omitempty"`
	ID                        string      `json:"id,omitempty"`
	Cluster                   string      `json:"cluster,omitempty"`
	Namespace                 string      `json:"namespace"`
	Kind                      string      `json:"kind,omitempty"`
	Workload                  string      `json:"workload"`
	Container                 string      `json:"container"`
	Replicas                  int32       `json:"replicas,omitempty"`
	CPURequestMilli           int64       `json:"cpuRequestMilli"`
	MemoryRequestBytes        int64       `json:"memoryRequestBytes"`
	CPULimitMilli             int64       `json:"cpuLimitMilli"`
	MemoryLimitBytes          int64       `json:"memoryLimitBytes"`
	CurrentCPURequestMilli    int64       `json:"currentCpuRequestMilli"`
	CurrentMemoryRequestBytes int64       `json:"currentMemoryRequestBytes"`
	CurrentCPULimitMilli      int64       `json:"currentCpuLimitMilli"`
	CurrentMemoryLimitBytes   int64       `json:"currentMemoryLimitBytes"`
	CPU                       Percentiles `json:"cpuStatisticsMilli"`
	Memory                    Percentiles `json:"memoryStatisticsBytes"`
	Confidence                string      `json:"confidence"`
	ConfidenceScore           float64     `json:"confidenceScore"`
	Risk                      string      `json:"risk"`
	Burstable                 bool        `json:"burstable"`
	CPUThrottlingAvailable    bool        `json:"cpuThrottlingAvailable,omitempty"`
	CPUThrottlingRatio        float64     `json:"cpuThrottlingRatio,omitempty"`
	CPUThrottlingPeakRatio    float64     `json:"cpuThrottlingPeakRatio,omitempty"`
	CPUThrottlingMaxRatio     float64     `json:"cpuThrottlingMaxRatio,omitempty"`
	CPUPressureAvailable      bool        `json:"cpuPressureAvailable,omitempty"`
	CPUPressureRatio          float64     `json:"cpuPressureRatio,omitempty"`
	CPUPressurePeakRatio      float64     `json:"cpuPressurePeakRatio,omitempty"`
	MemoryPressureAvailable   bool        `json:"memoryPressureAvailable,omitempty"`
	MemoryPressurePeakRatio   float64     `json:"memoryPressurePeakRatio,omitempty"`
	// CPULimitPinned means usage reached the CPU limit, so observed usage is
	// capped and true demand is unknown.
	CPULimitPinned            bool         `json:"cpuLimitPinned,omitempty"`
	Spikes                    SpikeProfile `json:"spikes"`
	Trends                    Trends       `json:"trends"`
	Backtest                  Backtest     `json:"backtest"`
	DataQuality               DataQuality  `json:"dataQuality"`
	EstimatedCPUChangePercent float64      `json:"estimatedCpuChangePercent,omitempty"`
	EstimatedMemoryChangePct  float64      `json:"estimatedMemoryChangePercent,omitempty"`
	Reason                    string       `json:"reason"`
	Warnings                  []string     `json:"warnings"`
	Applied                   bool         `json:"applied"`
	Policy                    Policy       `json:"effectivePolicy"`
	Provenance                Provenance   `json:"provenance,omitempty"`
	// Assessment is the verdict and its evidence. Recommendations stored
	// before v2 have none.
	Assessment *Assessment `json:"assessment,omitempty"`
	// Stability records hysteresis, cooldown, oscillation, and confirmation
	// decisions.
	Stability *Stability `json:"stability,omitempty"`
	// Candidates are the conservative, balanced, and aggressive
	// configurations for the same observations. They are for comparison only.
	Candidates []Candidate `json:"candidates,omitempty"`
}

// Approvable reports whether the recommendation may be approved. Legacy
// recommendations without an assessment keep their previous behavior.
func (recommendation Recommendation) Approvable() (bool, string) {
	if recommendation.Assessment == nil || recommendation.Assessment.Status == StatusRecommend {
		return true, ""
	}
	return false, fmt.Sprintf("the recommendation status is %s: %s", recommendation.Assessment.Status, strings.Join(recommendation.Assessment.StatusReasons, "; "))
}

// Expired reports whether a recommendation is past its explicit validity
// window. Recommendations without an expiry are historical/unverified rather
// than implicitly fresh, so callers that apply advice should additionally
// require verifiable workload provenance.
func (recommendation Recommendation) Expired(at time.Time) bool {
	return recommendation.Provenance.ExpiresAt != nil && !at.Before(*recommendation.Provenance.ExpiresAt)
}

func percentile(sortedValues []float64, q float64) float64 {
	position := q * float64(len(sortedValues)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	return sortedValues[lower] + (sortedValues[upper]-sortedValues[lower])*(position-float64(lower))
}

func statistics(values []float64, label string, maximum int64) (Percentiles, error) {
	if len(values) == 0 {
		return Percentiles{}, fmt.Errorf("%s samples are required", label)
	}
	if len(values) > maxSamples {
		return Percentiles{}, fmt.Errorf("%s samples exceed the maximum of %d", label, maxSamples)
	}
	clean := make([]float64, len(values))
	for index, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > float64(maximum) {
			return Percentiles{}, fmt.Errorf("%s sample at index %d is outside the supported range", label, index)
		}
		clean[index] = value
	}
	sort.Float64s(clean)
	return Percentiles{
		P50: percentile(clean, 0.50),
		P90: percentile(clean, 0.90),
		P95: percentile(clean, 0.95),
		P99: percentile(clean, 0.99),
		Max: clean[len(clean)-1],
	}, nil
}

func validatePolicy(policy Policy) error {
	for _, value := range []float64{policy.CPUSafetyMargin, policy.MemorySafetyMargin, policy.LimitSafetyMargin, policy.MaximumReduction} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("policy values must be finite")
		}
	}
	if policy.CPUSafetyMargin < 0 || policy.CPUSafetyMargin > 10 || policy.MemorySafetyMargin < 0 || policy.MemorySafetyMargin > 10 || policy.LimitSafetyMargin < 0 || policy.LimitSafetyMargin > 10 {
		return errors.New("safety margins must be between 0 and 10")
	}
	if policy.MinimumCPUMilli <= 0 || policy.MaximumCPUMilli < policy.MinimumCPUMilli || policy.MaximumCPUMilli > maxCPUMilli {
		return errors.New("CPU policy bounds are invalid")
	}
	if policy.MinimumMemoryBytes <= 0 || policy.MaximumMemoryBytes < policy.MinimumMemoryBytes || policy.MaximumMemoryBytes > maxMemoryBytes {
		return errors.New("memory policy bounds are invalid")
	}
	if policy.MaximumReduction < 0 || policy.MaximumReduction > 0.50 {
		return errors.New("maximum reduction must be between 0 and 0.5")
	}
	if policy.MinimumSamples < 2 || policy.MinimumSamples > maxSamples || policy.HighConfidenceSamples < policy.MinimumSamples || policy.HighConfidenceSamples > maxSamples {
		return errors.New("sample thresholds are invalid")
	}
	if !validPercentile(policy.CPUPercentile) || !validPercentile(policy.MemoryPercentile) {
		return errors.New("CPU and memory percentiles must be 0.9, 0.95, 0.99, or 1")
	}
	if policy.TrendHorizonDays < 1 || policy.TrendHorizonDays > 30 {
		return errors.New("trend horizon must be between 1 and 30 days")
	}
	if policy.CPULimitStrategy != CPULimitAdjust && policy.CPULimitStrategy != CPULimitRemove {
		return errors.New("CPU limit strategy must be adjust or remove")
	}
	if math.IsNaN(policy.MinimumChangeRatio) || policy.MinimumChangeRatio < 0.01 || policy.MinimumChangeRatio > 0.5 {
		return errors.New("minimum change ratio must be between 0.01 and 0.5")
	}
	if policy.CooldownHours < 1 || policy.CooldownHours > 720 {
		return errors.New("cooldown must be between 1 and 720 hours")
	}
	if policy.RequiredObservations < 1 || policy.RequiredObservations > 5 {
		return errors.New("required observations must be between 1 and 5")
	}
	return nil
}

func validateInput(input Input, policy Policy) error {
	for field, value := range map[string]string{"namespace": input.Namespace, "workload": input.Workload, "container": input.Container} {
		if strings.TrimSpace(value) == "" || len(value) > 253 {
			return fmt.Errorf("%s must contain 1 to 253 characters", field)
		}
	}
	if len(input.Cluster) > 253 || len(input.Kind) > 128 {
		return errors.New("cluster or workload kind is too long")
	}
	if input.CPURequestsMilli < 0 || input.CPURequestsMilli > maxCPUMilli || input.CPULimitMilli < 0 || input.CPULimitMilli > maxCPUMilli {
		return errors.New("CPU requests and limits are outside the supported range")
	}
	if input.MemoryRequestsBytes < 0 || input.MemoryRequestsBytes > maxMemoryBytes || input.MemoryLimitBytes < 0 || input.MemoryLimitBytes > maxMemoryBytes {
		return errors.New("memory requests and limits are outside the supported range")
	}
	if input.CPULimitMilli > 0 && input.CPULimitMilli < input.CPURequestsMilli {
		return errors.New("CPU limit cannot be lower than CPU request")
	}
	if input.MemoryLimitBytes > 0 && input.MemoryLimitBytes < input.MemoryRequestsBytes {
		return errors.New("memory limit cannot be lower than memory request")
	}
	if input.CPURequestsMilli > policy.MaximumCPUMilli || input.MemoryRequestsBytes > policy.MaximumMemoryBytes {
		return errors.New("current requests exceed the configured policy maximum")
	}
	if input.Criticality != "" && input.Criticality != "low" && input.Criticality != "medium" && input.Criticality != "high" {
		return errors.New("criticality must be low, medium, or high")
	}
	if input.SampleIntervalSeconds < 0 || input.ObservedContainerRestarts < 0 || input.ObservedOOMKills < 0 {
		return errors.New("sample interval and event counts cannot be negative")
	}
	if math.IsNaN(input.ObservedCPUThrottlingRatio) || input.ObservedCPUThrottlingRatio < 0 || input.ObservedCPUThrottlingRatio > 1 {
		return errors.New("CPU throttling ratio must be between 0 and 1")
	}
	if math.IsNaN(input.ObservedCPUThrottlingPeakRatio) || input.ObservedCPUThrottlingPeakRatio < 0 || input.ObservedCPUThrottlingPeakRatio > 1 {
		return errors.New("CPU throttling peak ratio must be between 0 and 1")
	}
	if math.IsNaN(input.ObservedCPUThrottlingMaxRatio) || input.ObservedCPUThrottlingMaxRatio < 0 || input.ObservedCPUThrottlingMaxRatio > 1 {
		return errors.New("CPU throttling maximum ratio must be between 0 and 1")
	}
	for _, ratio := range []float64{input.ObservedCPUPressureRatio, input.ObservedCPUPressurePeakRatio, input.ObservedMemoryPressurePeakRatio} {
		if math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
			return errors.New("pressure ratios must be between 0 and 1")
		}
	}
	if input.Replicas < 0 || input.Replicas > 100_000 {
		return errors.New("replicas must be between 0 and 100000")
	}
	if len(input.DataQualityIssues) > 32 {
		return errors.New("at most 32 data-quality issues may be supplied")
	}
	for _, issue := range input.DataQualityIssues {
		if strings.TrimSpace(issue) == "" || len(issue) > 256 {
			return errors.New("data-quality issues must contain 1 to 256 characters")
		}
	}
	if coverage := input.ReplicaCoverage; coverage != nil {
		counts := []int{
			int(coverage.ExpectedReplicas), coverage.DiscoveredReplicas, coverage.ObservedReplicas, coverage.MissingReplicas,
			coverage.ActiveReplicas, coverage.TerminatedReplicas, coverage.CPUObservedReplicas, coverage.MemoryObservedReplicas,
		}
		for _, count := range counts {
			if count < 0 || count > 100_000 {
				return errors.New("replica coverage counts must be between 0 and 100000")
			}
		}
		for _, count := range []int{int(coverage.PeakExpectedReplicas), int(coverage.MinimumExpectedReplicas), coverage.Revisions, coverage.ScalingEvents, coverage.ActiveSteps, coverage.ScaledToZeroSteps, coverage.AmbiguousSteps, coverage.UnattributedSteps} {
			if count < 0 || count > 1_000_000 {
				return errors.New("replica coverage step counts must be between 0 and 1000000")
			}
		}
		if coverage.Attribution != "" && coverage.Attribution != "historical" && coverage.Attribution != "live-pods" {
			return errors.New("replica coverage attribution must be historical or live-pods")
		}
		if len(coverage.Timeline) > 96 {
			return errors.New("replica coverage timeline may contain at most 96 buckets")
		}
		for _, bucket := range coverage.Timeline {
			for _, value := range []float64{bucket.ExpectedReplicas, bucket.CPUObservedReplicas, bucket.MemoryObservedReplicas} {
				if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100_000 {
					return errors.New("replica coverage timeline values are outside the supported range")
				}
			}
			if math.IsNaN(bucket.PopulationKnown) || bucket.PopulationKnown < 0 || bucket.PopulationKnown > 1 || bucket.ActiveSteps < 0 || bucket.End.Before(bucket.Start) {
				return errors.New("replica coverage timeline buckets are invalid")
			}
		}
		for _, ratio := range []float64{coverage.CPUReplicaCoverage, coverage.MemoryReplicaCoverage, coverage.CPUTemporalCoverage, coverage.MemoryTemporalCoverage, coverage.ExpectedReplicaHistoryCoverage, coverage.IdentityCoverage} {
			if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 || ratio > 1 {
				return errors.New("replica coverage ratios must be between 0 and 1")
			}
		}
		for _, ratio := range []float64{coverage.CPUImbalanceRatio, coverage.MemoryImbalanceRatio} {
			if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
				return errors.New("replica imbalance ratios cannot be negative")
			}
		}
		if len(coverage.Replicas) > 256 {
			return errors.New("replica coverage may contain at most 256 pods")
		}
		for _, replica := range coverage.Replicas {
			if replica.Pod == "" || len(replica.Pod) > 253 || replica.UID == "" || len(replica.UID) > 128 ||
				math.IsNaN(replica.CPUCoverage) || replica.CPUCoverage < 0 || replica.CPUCoverage > 1 ||
				math.IsNaN(replica.MemoryCoverage) || replica.MemoryCoverage < 0 || replica.MemoryCoverage > 1 {
				return errors.New("replica quality contains invalid identity or coverage")
			}
		}
		if input.Replicas > 0 && coverage.ExpectedReplicas != input.Replicas {
			return errors.New("replica coverage expected count must match the workload replica count")
		}
		if coverage.Complete && (coverage.MissingReplicas != 0 || coverage.CPUReplicaCoverage < 0.8 || coverage.MemoryReplicaCoverage < 0.8 || coverage.CPUTemporalCoverage < 0.8 || coverage.MemoryTemporalCoverage < 0.8) {
			return errors.New("complete replica coverage is inconsistent with missing replicas or coverage below 80 percent")
		}
	}
	if runtime := input.Runtime; runtime != nil {
		if runtime.Kind != RuntimeJVM || runtime.MaxHeapBytes < 0 || runtime.MaxHeapBytes > maxMemoryBytes ||
			math.IsNaN(runtime.MaxRAMPercentage) || runtime.MaxRAMPercentage < 0 || runtime.MaxRAMPercentage > 100 || len(runtime.Source) > 16 {
			return errors.New("runtime must be a jvm with a supported heap size and RAM percentage")
		}
	}
	if len(input.PriorRecommendations) > maxPriorRecommendations {
		return fmt.Errorf("at most %d prior recommendations may be supplied", maxPriorRecommendations)
	}
	for _, prior := range input.PriorRecommendations {
		if prior.CreatedAt.IsZero() || prior.CurrentCPURequestMilli < 0 || prior.CPURequestMilli < 0 || prior.CurrentMemoryRequestBytes < 0 || prior.MemoryRequestBytes < 0 ||
			prior.CurrentCPURequestMilli > maxCPUMilli || prior.CPURequestMilli > maxCPUMilli || prior.CurrentMemoryRequestBytes > maxMemoryBytes || prior.MemoryRequestBytes > maxMemoryBytes {
			return errors.New("prior recommendations must have a creation time and supported quantities")
		}
	}
	provenance := input.Provenance
	if len(provenance.WorkloadUID) > 128 || len(provenance.WorkloadResourceVersion) > 253 {
		return errors.New("workload provenance is too long")
	}
	if provenance.WorkloadGeneration < 0 {
		return errors.New("workload generation cannot be negative")
	}
	for label, fingerprint := range map[string]string{
		"source spec": provenance.SourceSpecFingerprint,
		"query":       provenance.QueryFingerprint,
	} {
		if fingerprint != "" && !validFingerprint(fingerprint) {
			return fmt.Errorf("%s fingerprint must be a lowercase SHA-256 digest", label)
		}
	}
	if (provenance.ObservationStart == nil) != (provenance.ObservationEnd == nil) {
		return errors.New("observation start and end must be supplied together")
	}
	if provenance.ObservationStart != nil && !provenance.ObservationEnd.After(*provenance.ObservationStart) {
		return errors.New("observation end must be after observation start")
	}
	if provenance.ExpiresAt != nil && provenance.ObservationEnd != nil && !provenance.ExpiresAt.After(*provenance.ObservationEnd) {
		return errors.New("recommendation expiry must be after the observation end")
	}
	return validateContext(input)
}

func validResources(resources ContainerResources) bool {
	return len(resources.Name) <= 253 &&
		resources.CPURequestMilli >= 0 && resources.CPURequestMilli <= maxCPUMilli && resources.CPULimitMilli >= 0 && resources.CPULimitMilli <= maxCPUMilli &&
		resources.MemoryRequestBytes >= 0 && resources.MemoryRequestBytes <= maxMemoryBytes && resources.MemoryLimitBytes >= 0 && resources.MemoryLimitBytes <= maxMemoryBytes
}

func validateContext(input Input) error {
	if pod := input.Pod; pod != nil {
		if len(pod.Containers) > 64 || len(pod.InitContainers) > 64 {
			return errors.New("a pod may describe at most 64 containers and 64 init containers")
		}
		for _, container := range pod.Containers {
			if !validResources(container) {
				return errors.New("pod container resources are outside the supported range")
			}
		}
		for _, container := range pod.InitContainers {
			if !validResources(container.ContainerResources) {
				return errors.New("init container resources are outside the supported range")
			}
		}
		if pod.OverheadCPUMilli < 0 || pod.OverheadCPUMilli > maxCPUMilli || pod.OverheadMemoryBytes < 0 || pod.OverheadMemoryBytes > maxMemoryBytes {
			return errors.New("pod overhead is outside the supported range")
		}
	}
	if policy := input.NamespacePolicy; policy != nil {
		if len(policy.LimitRanges) > 32 || len(policy.Quotas) > 32 {
			return errors.New("at most 32 LimitRanges and 32 ResourceQuotas may be supplied")
		}
		for _, limits := range policy.LimitRanges {
			if limits.Type != "Container" && limits.Type != "Pod" {
				return errors.New("LimitRange type must be Container or Pod")
			}
			if limits.MinCPUMilli < 0 || limits.MaxCPUMilli < 0 || limits.MinMemoryBytes < 0 || limits.MaxMemoryBytes < 0 ||
				limits.MaxCPULimitRequestRatio < 0 || limits.MaxMemoryLimitRequestRatio < 0 ||
				math.IsNaN(limits.MaxCPULimitRequestRatio) || math.IsNaN(limits.MaxMemoryLimitRequestRatio) {
				return errors.New("LimitRange values cannot be negative")
			}
		}
	}
	if len(input.Nodes) > 10_000 {
		return errors.New("at most 10000 nodes may be supplied")
	}
	for _, node := range input.Nodes {
		if node.CPUMilli < 0 || node.MemoryBytes < 0 {
			return errors.New("node capacity cannot be negative")
		}
	}
	if hpa := input.HPA; hpa != nil {
		if hpa.MinReplicas < 0 || hpa.MaxReplicas < 0 || hpa.CurrentReplicas < 0 || hpa.TargetCPUUtilization < 0 || hpa.TargetCPUUtilization > 10_000 ||
			(hpa.MaxReplicas > 0 && hpa.MinReplicas > hpa.MaxReplicas) {
			return errors.New("HPA settings are invalid")
		}
	}
	if forecast := input.Forecast; forecast != nil {
		for _, value := range []float64{forecast.CPUPeakMilli, forecast.CPUUpperMilli, forecast.MemoryPeakBytes, forecast.MemoryUpperBytes, forecast.IntervalLevel} {
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return errors.New("forecast values must be finite and non-negative")
			}
		}
		if forecast.CPUPeakMilli > float64(maxCPUMilli) || forecast.MemoryPeakBytes > float64(maxMemoryBytes) || forecast.IntervalLevel > 1 {
			return errors.New("forecast values are outside the supported range")
		}
		if coverage := forecast.EmpiricalCoverage; coverage != nil && (math.IsNaN(*coverage) || *coverage < 0 || *coverage > 1) {
			return errors.New("forecast coverage must be between 0 and 1")
		}
	}
	return nil
}

func validFingerprint(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func policyFingerprint(policy Policy) string {
	payload, _ := json.Marshal(policy) // Policy has no fallible JSON fields.
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func normalizedProvenance(value Provenance, policy Policy) Provenance {
	cloneTime := func(source *time.Time) *time.Time {
		if source == nil {
			return nil
		}
		utc := source.UTC()
		return &utc
	}
	value.ObservationStart = cloneTime(value.ObservationStart)
	value.ObservationEnd = cloneTime(value.ObservationEnd)
	value.ExpiresAt = cloneTime(value.ExpiresAt)
	value.PolicyFingerprint = policyFingerprint(policy)
	value.OptimizerVersion = AlgorithmVersion
	return value
}

func clampInt64(value, minimum, maximum int64) int64 {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

func roundedRecommendation(value float64, margin float64, minimum, maximum int64) int64 {
	if value > float64(maximum)/(1+margin) {
		return maximum
	}
	return clampInt64(int64(math.Ceil(value*(1+margin))), minimum, maximum)
}

func reductionFloor(current int64, maximumReduction float64) int64 {
	return int64(math.Ceil(float64(current) * (1 - maximumReduction)))
}

func changePercent(current, recommended int64) float64 {
	if current == 0 {
		return 0
	}
	return math.Round(((float64(recommended-current)/float64(current))*100)*100) / 100
}

// Recommend calculates a recommendation from observed samples. Low-quality
// datasets may result in increases, but never in reductions.
func Recommend(input Input) (Recommendation, error) {
	policy := DefaultPolicy()
	if input.Policy != nil {
		policy = normalizePolicy(*input.Policy)
	}
	if err := validatePolicy(policy); err != nil {
		return Recommendation{}, err
	}
	if err := validateInput(input, policy); err != nil {
		return Recommendation{}, err
	}

	cpuStats, err := statistics(input.CPUSamplesMilli, "CPU", maxCPUMilli)
	if err != nil {
		return Recommendation{}, err
	}
	memoryStats, err := statistics(input.MemorySamplesBytes, "memory", maxMemoryBytes)
	if err != nil {
		return Recommendation{}, err
	}

	sampleCount := min(len(input.CPUSamplesMilli), len(input.MemorySamplesBytes))
	quality := DataQuality{
		CPUSampleCount:    len(input.CPUSamplesMilli),
		MemorySampleCount: len(input.MemorySamplesBytes),
		MinimumRequired:   policy.MinimumSamples,
		Sufficient:        sampleCount >= policy.MinimumSamples && input.SampleIntervalSeconds > 0,
		Issues:            []string{},
		ReplicaCoverage:   input.ReplicaCoverage,
	}
	warnings := []string{}
	if sampleCount < policy.MinimumSamples {
		quality.Issues = append(quality.Issues, "insufficient samples for a safe reduction")
	}
	if input.SampleIntervalSeconds == 0 {
		quality.Issues = append(quality.Issues, "sample interval was not supplied; temporal coverage is unknown")
	}
	if len(input.DataQualityIssues) > 0 {
		quality.Sufficient = false
		quality.Issues = append(quality.Issues, input.DataQualityIssues...)
	}
	if coverage := input.ReplicaCoverage; coverage != nil {
		// Replica usage coverage alone cannot establish that the limited
		// container had spare CPU. Preserve the legacy samples-only API.
		if input.CPULimitMilli > 0 && !input.ObservedCPUThrottlingAvailable {
			quality.Sufficient = false
			if !slices.Contains(quality.Issues, MissingCPUThrottlingIssue) {
				quality.Issues = append(quality.Issues, MissingCPUThrottlingIssue)
			}
		}
		// Historical populations can scale during the observation window.
		// For a current pod snapshot, also account for missing desired pods.
		required := coverage.ActiveReplicas
		if coverage.Attribution != "historical" {
			required = max(required, int(coverage.ExpectedReplicas))
		}
		if !coverage.Complete || min(coverage.CPUObservedReplicas, coverage.MemoryObservedReplicas, coverage.ObservedReplicas) < required {
			quality.Sufficient = false
			quality.Issues = append(quality.Issues, "exact per-replica metric coverage is incomplete")
		}
	}
	if len(input.CPUSamplesMilli) != len(input.MemorySamplesBytes) {
		quality.Sufficient = false
		quality.Issues = append(quality.Issues, "CPU and memory sample counts differ; the observation grids cannot be correlated safely")
	}
	if !quality.Sufficient {
		warnings = append(warnings, "requests were not reduced because sample coverage, temporal coverage, or data quality is insufficient")
	}

	confidence := "low"
	confidenceScore := math.Min(0.49, float64(sampleCount)/float64(policy.MinimumSamples)*0.49)
	if quality.Sufficient {
		confidence = "medium"
		confidenceScore = 0.50 + math.Min(0.29, float64(sampleCount-policy.MinimumSamples)/float64(max(1, policy.HighConfidenceSamples-policy.MinimumSamples))*0.29)
	}
	if quality.Sufficient && sampleCount >= policy.HighConfidenceSamples {
		confidence = "high"
		confidenceScore = math.Min(0.99, 0.80+float64(sampleCount-policy.HighConfidenceSamples)/float64(policy.HighConfidenceSamples)*0.19)
	}
	confidenceScore = math.Round(confidenceScore*100) / 100

	maximumReduction := policy.MaximumReduction
	if strings.EqualFold(input.Kind, "StatefulSet") || input.Criticality == "high" {
		maximumReduction = math.Min(maximumReduction, 0.10)
		warnings = append(warnings, "stateful or high-criticality safeguards limit reductions to 10 percent")
	}
	if !quality.Sufficient {
		maximumReduction = 0
	}
	memoryMaximumReduction := maximumReduction
	// Removing a severe CPU bottleneck can increase concurrency and memory
	// demand. Preserve both memory amounts until that new load is measured.
	if input.severeCPUConstraint() {
		memoryMaximumReduction = 0
		warnings = append(warnings, "Severe CPU contention can mask memory demand. Reassess memory after CPU pressure subsides.")
	}
	if input.ObservedOOMKills > 0 {
		memoryMaximumReduction = 0
		warnings = append(warnings, "observed OOM kills prevent memory request and limit reductions")
	}
	memoryMaximumReduction, warnings = runtimeMemoryBound(input.Runtime, memoryMaximumReduction, warnings)

	// Size for where usage is heading, not only where it has been.
	trends := Trends{CPU: Trend(input.CPUSamplesMilli, input.SampleIntervalSeconds), Memory: Trend(input.MemorySamplesBytes, input.SampleIntervalSeconds)}
	if trends.Memory.Significant && trends.Memory.SlopePerDay > 0 {
		memoryMaximumReduction = 0
		message := fmt.Sprintf("The full-window memory trend was +%.1f%% per day (R² %.2f). Sizing retains a %d-day growth allowance.", trends.Memory.GrowthPerDayPercent, trends.Memory.RSquared, policy.TrendHorizonDays)
		if quality.Sufficient && !input.RecentRollout && input.ObservedContainerRestarts == 0 && continuingMemoryGrowth(input, trends.Memory) {
			message += " Growth continues in the latest quarter. Investigate a possible leak alongside traffic, heap, and cache growth."
		}
		warnings = append(warnings, message)
	}
	if trends.CPU.Significant && trends.CPU.SlopePerDay > 0 {
		warnings = append(warnings, fmt.Sprintf("CPU usage grows %.1f%% per day (R² %.2f); CPU is sized for %d days of growth", trends.CPU.GrowthPerDayPercent, trends.CPU.RSquared, policy.TrendHorizonDays))
	}

	// Frequent or recurring spikes are normal operation, not outliers, so
	// requests cover P99 rather than relying on spare node capacity.
	spikes := SpikeAnalysis(input.CPUSamplesMilli, input.SampleIntervalSeconds, input.SamplesStartTime)
	cpuStatistic := cpuStats.at(policy.CPUPercentile)
	regularSpikes := spikes.Classification == SpikesFrequent || spikes.Classification == SpikesRecurring
	if regularSpikes {
		message := fmt.Sprintf("CPU spikes %.1f times per day, lasting about %.0f minutes and reaching %.1fx median usage", spikes.SpikesPerDay, spikes.MedianDurationMinutes, spikes.PeakToMedian)
		if quality.Sufficient && cpuStats.P99 > cpuStatistic {
			cpuStatistic = cpuStats.P99
			message += "; the CPU request covers P99 so spikes do not depend on spare node capacity"
		}
		warnings = append(warnings, message)
	}
	if spikes.Classification == SpikesRecurring {
		when := "at the same time each day"
		if spikes.RecurringHourUTC != nil {
			when = fmt.Sprintf("daily around %02d:00 UTC", *spikes.RecurringHourUTC)
		}
		warnings = append(warnings, "CPU spikes recur "+when+"; scheduled scaling (a KEDA cron trigger or HPA) can serve them without permanently larger requests")
	}
	// Include the observed maximum so a narrow but material spike at the edge
	// of the P99 interpolation window is not incorrectly classified as steady.
	burstable := cpuStats.P50 > 0 && (cpuStats.P99/cpuStats.P50 >= 3 || cpuStats.Max/cpuStats.P50 >= 3)
	cpuSizing := trends.CPU.withUplift(cpuStatistic, policy.TrendHorizonDays)
	memorySizing := trends.Memory.withUplift(memoryStats.at(policy.MemoryPercentile), policy.TrendHorizonDays)
	// A calibrated forecast that expects more demand than history raises the
	// sizing statistic; a forecast never lowers it.
	forecastUsed := false
	cpuUncertainty, memoryUncertainty := 0.0, 0.0
	if forecast := input.Forecast; forecast != nil {
		cpuUncertainty = forecastWidth(forecast.CPUPeakMilli, forecast.CPUUpperMilli)
		memoryUncertainty = forecastWidth(forecast.MemoryPeakBytes, forecast.MemoryUpperBytes)
		if forecast.calibrated() {
			if forecast.CPUPeakMilli > cpuSizing {
				cpuSizing, forecastUsed = forecast.CPUPeakMilli, true
			}
			if forecast.MemoryPeakBytes > memorySizing {
				memorySizing, forecastUsed = forecast.MemoryPeakBytes, true
			}
		}
	}
	cpuMargin := dynamicMargin(policy.CPUSafetyMargin, input.CPUSamplesMilli, regularSpikes || burstable, cpuUncertainty, input)
	memoryMargin := dynamicMargin(policy.MemorySafetyMargin, input.MemorySamplesBytes, false, memoryUncertainty, input)
	cpuRequest := roundedRecommendation(cpuSizing, cpuMargin.Total, policy.MinimumCPUMilli, policy.MaximumCPUMilli)
	memoryRequest := roundedRecommendation(memorySizing, memoryMargin.Total, policy.MinimumMemoryBytes, policy.MaximumMemoryBytes)
	// A throttled container is CPU-constrained even when its averaged usage
	// looks low, so its CPU must not be reduced. Peak-interval throttling
	// counts too, so throttling concentrated in busy hours is not averaged
	// away. Usage that reached the limit is capped, so true demand is
	// unknown and must not be read as headroom.
	throttled := input.throttled()
	pinned := input.CPULimitMilli > 0 && cpuStats.Max >= float64(input.CPULimitMilli)*pinnedLimitFraction
	cpuMaximumReduction := maximumReduction
	if throttled {
		cpuMaximumReduction = 0
		if input.ObservedCPUThrottlingMaxRatio >= severePeakThrottlingThreshold {
			warnings = append(warnings, fmt.Sprintf("CPU was throttled in %.1f%% of scheduling periods in the worst observed interval. CPU was not reduced.", input.ObservedCPUThrottlingMaxRatio*100))
		} else {
			warnings = append(warnings, fmt.Sprintf("CPU was throttled in %.1f%% of scheduling periods overall and %.1f%% in peak intervals; CPU was not reduced", input.ObservedCPUThrottlingRatio*100, input.ObservedCPUThrottlingPeakRatio*100))
		}
	}
	if regularSpikes && float64(cpuRequest) < cpuStats.Max {
		cpuMaximumReduction = 0
		warnings = append(warnings, "Repeated CPU spikes exceed the percentile-based request. CPU was not reduced.")
	}
	if pinned {
		cpuMaximumReduction = 0
		warnings = append(warnings, "CPU usage reached the CPU limit, so observed usage is capped and true demand is higher than measured; CPU was not reduced")
	}
	// Waiting for CPU is saturation even when usage looks low.
	if input.ObservedCPUPressureRatio >= cpuPressureThreshold || input.ObservedCPUPressurePeakRatio >= cpuPressurePeakThreshold {
		cpuMaximumReduction = 0
		warnings = append(warnings, fmt.Sprintf("tasks waited for CPU %.1f%% of the time overall and %.1f%% in peak intervals (PSI); CPU was not reduced", input.ObservedCPUPressureRatio*100, input.ObservedCPUPressurePeakRatio*100))
	}
	if input.ObservedCPUPressureRatio >= severeCPUPressureThreshold && input.CPURequestsMilli > 0 {
		cpuRequest = max(cpuRequest, min(int64(math.Ceil(float64(input.CPURequestsMilli)*1.25)), policy.MaximumCPUMilli))
		warnings = append(warnings, "the CPU request was raised 25% because the container waited for CPU at least a fifth of the time; a larger request gives it a larger CPU share under contention")
	}
	if input.ObservedMemoryPressurePeakRatio >= memoryPressurePeakThreshold {
		memoryMaximumReduction = 0
		warnings = append(warnings, fmt.Sprintf("tasks stalled on memory reclaim %.1f%% of the time in peak intervals (PSI); memory was not reduced", input.ObservedMemoryPressurePeakRatio*100))
	}
	if input.CPURequestsMilli > 0 {
		cpuRequest = max(cpuRequest, reductionFloor(input.CPURequestsMilli, cpuMaximumReduction))
	}
	if input.MemoryRequestsBytes > 0 {
		memoryRequest = max(memoryRequest, reductionFloor(input.MemoryRequestsBytes, memoryMaximumReduction))
	}

	if burstable && !regularSpikes {
		warnings = append(warnings, "CPU usage is bursty; validate throttling and latency before applying")
	}
	if input.ObservedContainerRestarts > 0 {
		warnings = append(warnings, "container restarts were observed during the sample window")
	}
	if input.Autoscaling.HPAUtilizationBased {
		warnings = append(warnings, "changing CPU requests can change HPA utilization and replica behavior")
	}
	if input.Autoscaling.VPAControlsCPU {
		cpuRequest = input.CPURequestsMilli
		warnings = append(warnings, "CPU request is VPA-managed and was left unchanged")
	}
	if input.Autoscaling.VPAControlsMemory {
		memoryRequest = input.MemoryRequestsBytes
		warnings = append(warnings, "memory request is VPA-managed and was left unchanged")
	}
	if input.Autoscaling.KEDAEnabled {
		warnings = append(warnings, "KEDA is present; validate scaling triggers against the proposed requests")
	}

	// An absent limit means unlimited. Introducing a new limit can create CPU
	// throttling or OOM kills, so it is intentionally not done automatically.
	cpuLimit := int64(0)
	switch {
	case input.CPULimitMilli > 0 && policy.CPULimitStrategy == CPULimitRemove:
		warnings = append(warnings, "the CPU limit is recommended for removal so requests alone govern CPU share and throttling cannot occur")
		if input.CPULimitMilli == input.CPURequestsMilli && input.MemoryLimitBytes > 0 && input.MemoryLimitBytes == input.MemoryRequestsBytes {
			warnings = append(warnings, "removing the CPU limit changes the pod QoS class from Guaranteed to Burstable, which affects eviction order and static CPU pinning")
		}
	case input.CPULimitMilli > 0:
		cpuLimit = roundedRecommendation(cpuStats.at(math.Max(0.99, policy.CPUPercentile)), policy.LimitSafetyMargin, cpuRequest, policy.MaximumCPUMilli)
		cpuLimit = max(cpuLimit, reductionFloor(input.CPULimitMilli, cpuMaximumReduction))
		// Spikes above the limit are throttled, so the limit keeps headroom
		// above the largest observed spike.
		cpuLimit = max(cpuLimit, min(int64(math.Ceil(cpuStats.Max*(1+cpuLimitPeakHeadroom))), policy.MaximumCPUMilli))
		// An isolated severe interval blocks reductions. Only sustained or
		// repeated throttling or pinned usage justifies raising the limit.
		if input.ObservedCPUThrottlingRatio >= throttlingThreshold || input.ObservedCPUThrottlingPeakRatio >= peakThrottlingThreshold || pinned {
			raise := 1.25
			if input.ObservedCPUThrottlingRatio >= severeThrottlingThreshold || input.ObservedCPUThrottlingPeakRatio >= severePeakThrottlingThreshold {
				raise = 1.5
			}
			if throttled && pinned {
				raise += 0.25
			}
			cpuLimit = max(cpuLimit, min(int64(math.Ceil(float64(input.CPULimitMilli)*raise)), policy.MaximumCPUMilli))
			warnings = append(warnings, fmt.Sprintf("the CPU limit was raised %.0f%% to relieve throttling; removing the limit is an alternative", (raise-1)*100))
		}
		cpuLimit = max(cpuLimit, cpuRequest)
	default:
		warnings = append(warnings, "CPU limit is absent and no new limit was introduced")
	}
	memoryLimit := int64(0)
	if input.MemoryLimitBytes > 0 {
		memoryLimit = roundedRecommendation(memoryStats.at(math.Max(0.99, policy.MemoryPercentile)), policy.LimitSafetyMargin, memoryRequest, policy.MaximumMemoryBytes)
		memoryLimit = max(memoryLimit, reductionFloor(input.MemoryLimitBytes, memoryMaximumReduction))
		memoryLimit = max(memoryLimit, memoryRequest)
		// A memory limit below an observed peak would have OOM-killed the
		// container, and later peaks can exceed it, so the limit keeps
		// headroom above the peak that grows with the peak's variation.
		headroom := memoryPeakHeadroom(input.MemorySamplesBytes, input.SampleIntervalSeconds)
		if peakFloor := int64(math.Ceil(memoryStats.Max * (1 + headroom))); memoryLimit < peakFloor {
			// Never raise the limit only to add headroom the current limit lacks.
			peakFloor = min(peakFloor, max(memoryLimit, input.MemoryLimitBytes, int64(math.Ceil(memoryStats.Max*(1+memoryLimitPeakHeadroom)))))
			if memoryLimit < peakFloor {
				memoryLimit = min(peakFloor, policy.MaximumMemoryBytes)
				warnings = append(warnings, fmt.Sprintf("memory limit keeps %.0f%% headroom above the observed peak, because the peak varies between periods", headroom*100))
			}
		}
	} else {
		warnings = append(warnings, "memory limit is absent and no new limit was introduced")
	}
	memoryRequest, memoryLimit, warnings = runtimeMemoryFloor(input, memoryRequest, memoryLimit, policy.MaximumMemoryBytes, warnings)

	risk := "low"
	if confidence != "high" || burstable || throttled || pinned || regularSpikes || input.Autoscaling.HPAUtilizationBased {
		risk = "medium"
	}
	if confidence == "low" || input.ObservedOOMKills > 0 || strings.EqualFold(input.Kind, "StatefulSet") || input.Criticality == "high" || input.Autoscaling.VPAControlsCPU || input.Autoscaling.VPAControlsMemory {
		risk = "high"
	}

	// Round to readable quantities (always upward), keep VPA-managed values
	// exactly as they are, then protect the QoS class and fit LimitRanges.
	values := sizing{
		cpuRequest: min(RoundCPU(cpuRequest), policy.MaximumCPUMilli), cpuLimit: min(RoundCPU(cpuLimit), policy.MaximumCPUMilli),
		memoryRequest: min(RoundMemory(memoryRequest), policy.MaximumMemoryBytes), memoryLimit: min(RoundMemory(memoryLimit), policy.MaximumMemoryBytes),
	}
	// Policy ceilings may be lower than an existing limit. They must not
	// override the allowed reduction or cut a limit after an OOM.
	if values.cpuLimit > 0 {
		values.cpuLimit = max(values.cpuLimit, reductionFloor(input.CPULimitMilli, cpuMaximumReduction))
	}
	if values.memoryLimit > 0 {
		values.memoryLimit = max(values.memoryLimit, reductionFloor(input.MemoryLimitBytes, memoryMaximumReduction))
	}
	if input.Autoscaling.VPAControlsCPU {
		values.cpuRequest = input.CPURequestsMilli
	}
	if input.Autoscaling.VPAControlsMemory {
		values.memoryRequest = input.MemoryRequestsBytes
	}
	if values.cpuLimit > 0 {
		values.cpuLimit = max(values.cpuLimit, values.cpuRequest)
	}
	if values.memoryLimit > 0 {
		values.memoryLimit = max(values.memoryLimit, values.memoryRequest)
	}
	var qos QoS
	var limitRangeChecks []Check
	if !input.skipAssessment {
		values, qos = protectQoS(input, values, policy.CPULimitStrategy == CPULimitRemove)
		values, limitRangeChecks = applyLimitRanges(input, values)
		if values.cpuLimit > policy.MaximumCPUMilli || values.memoryLimit > policy.MaximumMemoryBytes {
			limitRangeChecks = append(limitRangeChecks, Check{Name: "Policy maximum", Status: CheckFail, Detail: "A safe limit exceeds the configured maximum. Review the policy ceiling before resizing."})
		}
		if qos.Protected {
			warnings = append(warnings, "the pod is Guaranteed, so recommended requests equal limits to keep its QoS class")
		}
		for _, check := range limitRangeChecks {
			if check.Status == CheckAdjusted {
				warnings = append(warnings, check.Name+": "+check.Detail)
			}
		}
	}
	var stability *Stability
	if !input.skipAssessment {
		result := applyStability(input, policy, &values, struct{ cpu, memory bool }{cpu: throttled || pinned, memory: input.ObservedOOMKills > 0})
		stability = &result
		for _, message := range result.SuppressedChanges {
			warnings = append(warnings, message+"; it was not changed")
		}
		for _, message := range result.ReductionsHeld {
			warnings = append(warnings, "reduction held for "+message)
		}
	}
	nativeSidecar := false
	if input.Pod != nil && !input.skipAssessment {
		for _, init := range input.Pod.InitContainers {
			if init.Name == input.Container && init.Sidecar {
				nativeSidecar = true
			}
		}
		// Admission and stabilization can change the preliminary QoS calculation.
		proposed := values.resources(input.Container)
		finalContainers, _ := podContainers(input, &proposed)
		qos.Recommended = podQoS(finalContainers)
		if qos.Current != qos.Recommended {
			limitRangeChecks = append(limitRangeChecks, Check{Name: "QoS preservation", Status: CheckFail, Detail: "Proposed changes alter pod QoS. Hold for an explicit operator decision."})
			warnings = append(warnings, "QoS would change. Do not apply this projection automatically.")
		}
	}
	if values.memoryLimit > 0 && float64(values.memoryLimit) < memoryStats.Max && !input.skipAssessment {
		warnings = append(warnings, "High OOM risk: proposed memory limit is below the observed maximum")
		limitRangeChecks = append(limitRangeChecks, Check{Name: "Observed memory peak", Status: CheckFail, Detail: "Memory ceiling is below the observed working-set maximum."})
	}
	cpuRequest, cpuLimit, memoryRequest, memoryLimit = values.cpuRequest, values.cpuLimit, values.memoryRequest, values.memoryLimit

	recommendation := Recommendation{
		NativeSidecar:             nativeSidecar,
		Cluster:                   input.Cluster,
		Namespace:                 input.Namespace,
		Kind:                      input.Kind,
		Workload:                  input.Workload,
		Container:                 input.Container,
		Replicas:                  input.Replicas,
		CPURequestMilli:           cpuRequest,
		MemoryRequestBytes:        memoryRequest,
		CPULimitMilli:             cpuLimit,
		MemoryLimitBytes:          memoryLimit,
		CurrentCPURequestMilli:    input.CPURequestsMilli,
		CurrentMemoryRequestBytes: input.MemoryRequestsBytes,
		CurrentCPULimitMilli:      input.CPULimitMilli,
		CurrentMemoryLimitBytes:   input.MemoryLimitBytes,
		CPU:                       cpuStats,
		Memory:                    memoryStats,
		Confidence:                confidence,
		ConfidenceScore:           confidenceScore,
		Risk:                      risk,
		Burstable:                 burstable,
		CPUThrottlingAvailable:    input.throttlingAvailable(),
		CPUThrottlingRatio:        math.Round(input.ObservedCPUThrottlingRatio*10_000) / 10_000,
		CPUThrottlingPeakRatio:    math.Round(input.ObservedCPUThrottlingPeakRatio*10_000) / 10_000,
		CPUThrottlingMaxRatio:     math.Round(input.ObservedCPUThrottlingMaxRatio*10_000) / 10_000,
		CPUPressureAvailable:      input.cpuPressureAvailable(),
		CPUPressureRatio:          math.Round(input.ObservedCPUPressureRatio*10_000) / 10_000,
		CPUPressurePeakRatio:      math.Round(input.ObservedCPUPressurePeakRatio*10_000) / 10_000,
		MemoryPressureAvailable:   input.memoryPressureAvailable(),
		MemoryPressurePeakRatio:   math.Round(input.ObservedMemoryPressurePeakRatio*10_000) / 10_000,
		CPULimitPinned:            pinned,
		Spikes:                    spikes,
		DataQuality:               quality,
		EstimatedCPUChangePercent: changePercent(input.CPURequestsMilli, cpuRequest),
		EstimatedMemoryChangePct:  changePercent(input.MemoryRequestsBytes, memoryRequest),
		Reason:                    fmt.Sprintf("%s CPU and %s memory with policy safety margins, resource floors, and bounded reductions", percentileLabel(policy.CPUPercentile), percentileLabel(policy.MemoryPercentile)),
		Warnings:                  warnings,
		Applied:                   false,
		Policy:                    policy,
		Provenance:                normalizedProvenance(input.Provenance, policy),
		Trends:                    trends,
		Backtest:                  backtest(input, cpuRequest, cpuLimit, memoryRequest, memoryLimit),
		Stability:                 stability,
	}
	if !input.skipAssessment {
		recommendation.Assessment = assess(input, values, facts{
			policy: policy, quality: quality, trends: trends, cpuStats: cpuStats, memoryStats: memoryStats, cpuStatistic: cpuStatistic,
			regularSpikes: regularSpikes, burstable: burstable, throttled: throttled, pinned: pinned,
			cpuMargin: cpuMargin, memoryMargin: memoryMargin, qos: qos, limitRangeChecks: limitRangeChecks,
			forecastUsed: forecastUsed, confidenceScore: confidenceScore, risk: risk, stability: stability,
		})
	}
	if !input.skipAssessment && !input.skipCandidates {
		recommendation.Candidates = candidates(input, policy)
	}
	return recommendation, nil
}

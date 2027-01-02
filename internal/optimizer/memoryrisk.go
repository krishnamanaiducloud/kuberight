package optimizer

import (
	"math"
	"time"
)

const (
	linearSlopeZ95       = 1.96
	secondsPerDayFloat   = 86_400.0
	minimumLimitHeadroom = 0
)

// MemoryRisk is a conservative, workload-level interpretation of the memory
// samples already used by the optimizer. A rising working-set trend is not a
// leak diagnosis, and a linear limit crossing is not a guaranteed OOM time.
type MemoryRisk struct {
	GrowthClassification    string   `json:"growthClassification"`
	GrowthConfidence        string   `json:"growthConfidence"`
	GrowthSeverity          string   `json:"growthSeverity"`
	GrowthBytesPerDay       float64  `json:"growthBytesPerDay"`
	GrowthPercentPerDay     float64  `json:"growthPercentPerDay"`
	TrendRSquared           float64  `json:"trendRSquared"`
	ObservationSeconds      int64    `json:"observationSeconds"`
	OOMKills                int64    `json:"oomKills"`
	OOMHistoryAvailable     bool     `json:"oomHistoryAvailable"`
	MemoryPressureAvailable bool     `json:"memoryPressureAvailable"`
	MemoryPressurePeakRatio float64  `json:"memoryPressurePeakRatio"`
	LimitStatus             string   `json:"limitStatus"`
	LimitConfidence         string   `json:"limitConfidence"`
	LimitSeverity           string   `json:"limitSeverity"`
	CurrentBytes            float64  `json:"currentBytes"`
	PeakBytes               float64  `json:"peakBytes"`
	LimitBytes              int64    `json:"limitBytes"`
	HeadroomBytes           float64  `json:"headroomBytes"`
	TimeToLimitSeconds      *int64   `json:"timeToLimitSeconds,omitempty"`
	FastBoundSeconds        *int64   `json:"fastBoundSeconds,omitempty"`
	SlowBoundSeconds        *int64   `json:"slowBoundSeconds,omitempty"`
	Model                   string   `json:"model,omitempty"`
	SupportingEvidence      []string `json:"supportingEvidence"`
	ContradictoryEvidence   []string `json:"contradictoryEvidence"`
	Limitations             []string `json:"limitations"`
}

// continuingMemoryGrowth requires the most recent quarter of the history
// to support a positive slope, too. A startup ramp or a single level shift
// can have a high full-window R² long after the working set has stabilized.
func continuingMemoryGrowth(input Input, trend TrendSummary) bool {
	if !trend.Significant || trend.SlopePerDay <= 0 {
		return false
	}
	recent := input.MemorySamplesBytes[len(input.MemorySamplesBytes)*3/4:]
	slope, se := linearSlopeAndErrorPerDay(recent, input.SampleIntervalSeconds)
	return se >= 0 && slope-linearSlopeZ95*se > 0
}

// assessMemoryRisk labels sustained growth as suspicious and estimates a
// linear limit crossing only when the same temporal/data-quality gates used
// for reductions pass. Confidence describes trend evidence, not leak certainty.
func assessMemoryRisk(input Input, trend TrendSummary, dataSufficient bool) MemoryRisk {
	risk := MemoryRisk{
		GrowthClassification:  "insufficient_data",
		GrowthConfidence:      "low",
		GrowthSeverity:        "unknown",
		OOMKills:              input.ObservedOOMKills,
		OOMHistoryAvailable:   input.ObservedOOMAvailable || input.ReplicaCoverage == nil && input.ObservedOOMKills > 0,
		LimitStatus:           "insufficient_data",
		LimitConfidence:       "low",
		LimitSeverity:         "unknown",
		SupportingEvidence:    []string{},
		ContradictoryEvidence: []string{},
		Limitations: []string{
			"Container working-set metrics cannot confirm an application memory leak; cache, workload demand, runtime heap, and native memory are not separated.",
			"The time-to-limit estimate is a linear extrapolation, not a predicted OOM time or guarantee.",
			"The slope range uses ordinary least squares and an independence assumption; time-series autocorrelation may make the range too narrow.",
		},
	}
	if input.SampleIntervalSeconds > 0 && len(input.MemorySamplesBytes) > 1 {
		risk.ObservationSeconds = int64(len(input.MemorySamplesBytes)-1) * input.SampleIntervalSeconds
	}
	if len(input.MemorySamplesBytes) > 0 {
		risk.CurrentBytes = input.MemorySamplesBytes[len(input.MemorySamplesBytes)-1]
		for _, sample := range input.MemorySamplesBytes {
			risk.PeakBytes = math.Max(risk.PeakBytes, sample)
		}
	}
	risk.LimitBytes = input.MemoryLimitBytes
	risk.HeadroomBytes = math.Max(0, float64(input.MemoryLimitBytes)-risk.CurrentBytes)
	risk.MemoryPressureAvailable = input.memoryPressureAvailable()
	risk.MemoryPressurePeakRatio = input.ObservedMemoryPressurePeakRatio
	risk.GrowthBytesPerDay = trend.SlopePerDay
	risk.GrowthPercentPerDay = trend.GrowthPerDayPercent
	risk.TrendRSquared = trend.RSquared

	usable := dataSufficient && input.SampleIntervalSeconds > 0 && len(input.MemorySamplesBytes) >= DefaultPolicy().MinimumSamples
	continuing := usable && continuingMemoryGrowth(input, trend)
	if !usable {
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "history or metric coverage does not meet the optimizer data-quality gate")
	} else if continuing {
		risk.GrowthClassification = "suspicious_growth"
		risk.GrowthSeverity = "warning"
		risk.GrowthConfidence = "medium"
		risk.SupportingEvidence = append(risk.SupportingEvidence,
			"working-set samples show a sustained positive linear trend, including the most recent quarter",
			"trend explains a material share of the observed variance (R² threshold passed)")
		if risk.ObservationSeconds >= int64((7*24*time.Hour)/time.Second) && trend.RSquared >= 0.8 {
			risk.GrowthConfidence = "high"
		}
	} else {
		risk.GrowthClassification = "stable_or_unconfirmed"
		risk.GrowthSeverity = "info"
		if trend.Significant && trend.SlopePerDay > 0 {
			risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "The most recent quarter does not confirm continued growth. Earlier warm-up, cache growth, or a change in workload could explain the full-window slope.")
		} else {
			risk.SupportingEvidence = append(risk.SupportingEvidence, "no significant positive working-set trend passed the configured duration, growth, and fit thresholds")
		}
	}
	if input.ObservedContainerRestarts > 0 {
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "container restarts occurred in the observation window; growth across restart boundaries may not represent one continuous process")
	}
	if input.RecentRollout {
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "a recent rollout may have changed the workload behavior represented by this history")
	}
	if input.ObservedContainerRestarts > 0 || input.RecentRollout {
		risk.GrowthConfidence = "low"
	}
	if input.ObservedOOMKills > 0 {
		risk.SupportingEvidence = append(risk.SupportingEvidence, "OOM-kill evidence was observed in the window; this is an impact signal, not proof of a leak")
	} else if !risk.OOMHistoryAvailable {
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "OOM history could not be verified for one or more restarted containers")
	}
	if risk.MemoryPressureAvailable {
		risk.SupportingEvidence = append(risk.SupportingEvidence, "memory PSI was available; peak reclaim-stall ratio was measured")
	} else {
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "memory PSI is unavailable; pressure must not be interpreted as zero")
	}

	switch {
	case input.MemoryLimitBytes <= minimumLimitHeadroom:
		risk.LimitStatus = "no_limit_configured"
		risk.ContradictoryEvidence = append(risk.ContradictoryEvidence, "no positive memory limit is configured, so time-to-limit is undefined")
		return risk
	// A confirmed kill is direct evidence even before the trend is usable.
	case input.ObservedOOMKills > 0:
		risk.LimitStatus = "oom_observed"
		risk.LimitSeverity = "high"
		risk.LimitConfidence = "medium"
		return risk
	case !usable:
		risk.LimitStatus = "insufficient_data"
		return risk
	case risk.CurrentBytes >= float64(input.MemoryLimitBytes):
		risk.LimitStatus = "sample_at_or_above_limit"
		risk.LimitSeverity = "critical"
		risk.LimitConfidence = "high"
		risk.SupportingEvidence = append(risk.SupportingEvidence, "latest working-set sample is at or above the configured memory limit")
		return risk
	case !trend.Significant || trend.SlopePerDay <= 0:
		risk.LimitStatus = "no_significant_growth"
		risk.LimitSeverity = "low"
		risk.LimitConfidence = "low"
		return risk
	case input.ObservedContainerRestarts > 0 || input.RecentRollout:
		risk.LimitStatus = "history_discontinuous"
		return risk
	case !continuing:
		risk.LimitStatus = "growth_uncertainty_too_high"
		return risk
	}

	slope, slopeError := linearSlopeAndErrorPerDay(input.MemorySamplesBytes, input.SampleIntervalSeconds)
	if slope <= 0 || slopeError < 0 || slope-linearSlopeZ95*slopeError <= 0 {
		risk.LimitStatus = "growth_uncertainty_too_high"
		return risk
	}
	remaining := float64(input.MemoryLimitBytes) - risk.CurrentBytes
	if remaining <= 0 {
		risk.LimitStatus = "sample_at_or_above_limit"
		risk.LimitSeverity = "critical"
		return risk
	}
	fastRate := slope + linearSlopeZ95*slopeError
	slowRate := slope - linearSlopeZ95*slopeError
	if fastRate <= 0 || slowRate <= 0 {
		risk.LimitStatus = "growth_uncertainty_too_high"
		return risk
	}
	pointValue := remaining / slope * secondsPerDayFloat
	fastValue := remaining / fastRate * secondsPerDayFloat
	slowValue := remaining / slowRate * secondsPerDayFloat
	maxSeconds := float64(int64(^uint64(0) >> 1))
	if pointValue > maxSeconds || fastValue > maxSeconds || slowValue > maxSeconds {
		risk.LimitStatus = "growth_uncertainty_too_high"
		return risk
	}
	pointSeconds := int64(math.Round(pointValue))
	fastSeconds := int64(math.Round(fastValue))
	slowSeconds := int64(math.Round(slowValue))
	risk.LimitStatus = "estimated_linear_crossing"
	risk.LimitConfidence = "medium"
	risk.TimeToLimitSeconds = &pointSeconds
	risk.FastBoundSeconds = &fastSeconds
	risk.SlowBoundSeconds = &slowSeconds
	risk.Model = "linear_working_set_trend"
	risk.SupportingEvidence = append(risk.SupportingEvidence, "positive growth slope remains above zero under the approximate 95% ordinary-least-squares slope range")
	switch {
	case slowSeconds <= int64((24*time.Hour)/time.Second):
		risk.LimitSeverity = "high"
	case slowSeconds <= int64((7*24*time.Hour)/time.Second):
		risk.LimitSeverity = "medium"
	default:
		risk.LimitSeverity = "low"
	}
	return risk
}

// linearSlopeAndErrorPerDay returns the OLS slope and its standard error in
// units/day. It is only used as a conservative evidence gate; its interval is
// explicitly not a calibrated forecast interval.
func linearSlopeAndErrorPerDay(values []float64, intervalSeconds int64) (float64, float64) {
	n := len(values)
	if n < 3 || intervalSeconds <= 0 {
		return 0, -1
	}
	var sumX, sumY float64
	for index, value := range values {
		sumX += float64(index) * float64(intervalSeconds) / secondsPerDayFloat
		sumY += value
	}
	meanX, meanY := sumX/float64(n), sumY/float64(n)
	var sxx, sxy float64
	for index, value := range values {
		x := float64(index) * float64(intervalSeconds) / secondsPerDayFloat
		sxx += (x - meanX) * (x - meanX)
		sxy += (x - meanX) * (value - meanY)
	}
	if sxx <= 0 {
		return 0, -1
	}
	slope := sxy / sxx
	var residuals float64
	for index, value := range values {
		x := float64(index) * float64(intervalSeconds) / secondsPerDayFloat
		residual := value - (meanY + slope*(x-meanX))
		residuals += residual * residual
	}
	standardError := math.Sqrt((residuals / float64(n-2)) / sxx)
	return slope, standardError
}

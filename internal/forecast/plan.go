package forecast

import "math"

// HistoryPlan counts disjoint, full-horizon blocks for a regular series.
// Counts refer to samples available at the forecast origin. An external test
// needs another horizon of later, measured values. MinimumCalibrationSamples
// is zero when even the maximum number of folds cannot supply both tails.
// Larger-than-maximum minima are reported explicitly, never silently capped.
type HistoryPlan struct {
	MinimumForecastSamples    int `json:"minimumForecastSamples"`
	MinimumSelectionSamples   int `json:"minimumSelectionSamples"`
	MinimumCalibrationSamples int `json:"minimumCalibrationSamples"`
	SelectionFolds            int `json:"selectionFolds"`
	CalibrationFolds          int `json:"calibrationFolds"`
	EvaluationFolds           int `json:"evaluationFolds"`
	TrainingSamples           int `json:"trainingSamples"`
	MaxHistorySamples         int `json:"maxHistorySamples"`
	MaxHorizonSteps           int `json:"maxHorizonSteps"`
}

// PlanHistory returns the contiguous-grid budget before fitting. Unlike a
// forecast it accepts a short prefix so collectors can schedule the next
// eligible score. Missing evaluation blocks reduce the counts in Validation.
func PlanHistory(samples, horizon int, level float64) (HistoryPlan, error) {
	if samples < 0 || samples > maximumHistory {
		return HistoryPlan{}, rejected("history length must be between 0 and %d", maximumHistory)
	}
	if horizon < 1 || horizon > maximumHorizon || !(level > 0.5 && level < 1) {
		return HistoryPlan{}, rejected("invalid horizon or confidence level")
	}
	return historyPlan(samples, horizon, level), nil
}

const minimumCalibrationFolds = 3

func historyPlan(n, h int, level float64) HistoryPlan {
	prefix := max(minimumTraining, h)
	plan := HistoryPlan{
		MinimumForecastSamples:  max(minimumHistory, h),
		MinimumSelectionSamples: max(minimumHistory, prefix+2*h),
		TrainingSamples:         n,
		MaxHistorySamples:       maximumHistory,
		MaxHorizonSteps:         maximumHorizon,
	}
	// Reserve one horizon for internal testing. Give up to half the
	// remaining blocks to calibration, keeping at least three for selection
	// before claiming calibrated intervals. Older unused history stays in
	// the training prefix so seasonal models retain enough cycles.
	for k := minimumCalibrationFolds; k <= intervalOrigins; k++ {
		if supportedTails(k*h, level) {
			plan.MinimumCalibrationSamples = max(minimumHistory, prefix+(1+2*k)*h)
			break
		}
	}
	if n < plan.MinimumForecastSamples || n < prefix+h {
		return plan
	}
	plan.EvaluationFolds = 1
	available := (n-prefix)/h - 1
	if available >= 2*minimumCalibrationFolds {
		plan.CalibrationFolds = min(intervalOrigins, available/2)
	}
	plan.SelectionFolds = min(validationOrigins, available-plan.CalibrationFolds)
	plan.TrainingSamples = n - (1+plan.SelectionFolds+plan.CalibrationFolds)*h
	return plan
}

// For a two-sided distribution-free interval, using the observed extremes
// is insufficient when the finite-sample covering rank is beyond the data.
func supportedTails(n int, level float64) bool {
	return math.Ceil(float64(n+1)*(1+level)/2) <= float64(n)
}

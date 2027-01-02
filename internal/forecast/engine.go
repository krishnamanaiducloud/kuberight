package forecast

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

// EngineVersion identifies the built-in models and selection rules. It
// changes whenever their output would.
const EngineVersion = "builtin-4"

const (
	// minimumTraining is the shortest series any validation fold fits on.
	minimumTraining = 24
	// minimumHistory is the shortest series the engine forecasts from.
	minimumHistory = 48
	// maximumHistory bounds memory and time per request.
	maximumHistory = 10_080
	maximumHorizon = 2_160
	// maximumOrigins bounds the rolling-origin validation and backtests.
	validationOrigins = 3
	// intervalOrigins is how many past origins, at most, supply the errors
	// that intervals are built from. More errors make the tail quantiles
	// trustworthy. The newest horizon is reserved for evaluation.
	intervalOrigins = 24
	maximumOrigins  = 10
	// winsorizeMADs is how far from the median, in robust standard
	// deviations, a training value may lie before it is clipped for fitting.
	winsorizeMADs = 8.0
	// interpolateSteps is the longest gap filled by interpolation.
	interpolateSteps = 3
)

// Engine is KubeRight's built-in forecaster. It runs inside the API
// process, keeps no state between requests, and bounds how many forecasts
// run at once so forecasting cannot starve the API. It is safe for
// concurrent use.
type Engine struct {
	slots chan struct{}
	now   func() time.Time
}

// NewEngine returns an engine that runs at most concurrency forecasts at
// once.
func NewEngine(concurrency int) *Engine {
	return &Engine{slots: make(chan struct{}, max(1, concurrency)), now: time.Now}
}

// Ready reports that the engine can serve: it has no dependencies.
func (engine *Engine) Ready(context.Context) error { return nil }

func (engine *Engine) acquire(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBusy, err)
	}
	select {
	case engine.slots <- struct{}{}:
		return func() { <-engine.slots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %v", ErrBusy, ctx.Err())
	}
}

func rejected(format string, values ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrRejected}, values...)...)
}

// run is one forecast: the chosen model's predictions and intervals and the
// evidence for that choice.
type run struct {
	model                           string
	baseline                        string
	predictions                     []float64
	lower, upper                    []float64
	origins                         int
	partialSelection, scoredTargets int
	plan                            HistoryPlan
	intervalWidth, intervalScore    *float64
	scores                          []candidateScore
	calibration                     *Calibration
	skill                           *float64
	holdout                         *Score
	fallback                        []string
	daily                           int
	weekly                          int
	clipped                         int
}

type candidateScore struct {
	Model string   `json:"model"`
	MAE   float64  `json:"mae"`
	RMSE  float64  `json:"rmse"`
	WAPE  *float64 `json:"wape"`
}

// Forecast predicts the next request.Horizon values of the series.
func (engine *Engine) Forecast(ctx context.Context, request Request) (Response, error) {
	release, err := engine.acquire(ctx)
	if err != nil {
		return Response{}, err
	}
	defer release()
	level, interval, err := validateCommon(request.Horizon, request.IntervalSeconds, request.Resource, request.ConfidenceLevel)
	if err != nil {
		return Response{}, err
	}
	values, interpolated, dropped, err := prepare(request.Samples, request.Timestamps, interval)
	if err != nil {
		return Response{}, err
	}
	if request.Horizon > len(values)-interpolated {
		return Response{}, fmt.Errorf("%w: the horizon of %d steps is longer than the %d steps of usable history; KubeRight does not forecast further ahead than it has observed", ErrInsufficientHistory, request.Horizon, len(values)-interpolated)
	}
	result := forecastResource(values, request.Horizon, interval, level, request.Resource)
	jitter, merged := irregularity(request.Timestamps, interval)
	incomplete := interpolated > 0 || dropped > 0 || jitter > 0 || merged > 0
	if incomplete {
		result.calibration.Calibrated = false
	}
	now := engine.now().UTC()
	response := Response{
		Predictions: result.predictions, ConfidenceIntervals: make([]Interval, request.Horizon),
		Model: result.model, ModelVersion: EngineVersion, FallbackUsed: len(result.fallback) > 0, FallbackReasons: result.fallback,
		Confidence: confidence(result, level), GeneratedAt: now, Calibration: result.calibration,
		Warning:       "Forecasts are advisory. Model selection uses earlier folds. Holdout scores, when available, describe a separate later period.",
		ModelMetadata: &ModelMetadata{Name: result.model, Version: EngineVersion, FeatureSchema: "univariate", TrainedAt: now, TrainingSamples: len(values)},
	}
	// These are the forecast error targets for predictable series. A short
	// evaluation, undefined WAPE, or missed target cannot support high
	// confidence, even when the chosen model beat a weaker baseline.
	target := 0.15
	if request.Resource == "memory" {
		target = 0.10
	}
	reason := ""
	switch {
	case incomplete:
		reason = fmt.Sprintf("irregular history (%d missing slots, %d discarded slots, %d off-grid timestamps, %d same-slot merges). Only measured targets were scored", interpolated, dropped, jitter, merged)
	case result.holdout == nil:
		reason = "no complete independent evaluation horizon"
	case result.holdout.WAPE == nil:
		reason = "zero observed demand makes relative error undefined"
	case result.holdout.Samples < 3:
		reason = "fewer than three held-out observations"
	case result.plan.SelectionFolds < validationOrigins:
		reason = "fewer than three complete model-selection blocks"
	case !result.calibration.Calibrated:
		reason = "insufficient independent calibration blocks or tail observations"
	case result.holdout.MeanIntervalWidth >= 1:
		reason = "mean interval width reaches the mean observed demand"
	case math.Abs(result.holdout.Coverage-level) > .050000001:
		reason = fmt.Sprintf("held-out interval coverage %.1f%% differs from nominal by over five percentage points", 100*result.holdout.Coverage)
	case *result.holdout.WAPE >= target:
		reason = fmt.Sprintf("held-out WAPE %.1f%% missed the %.0f%% error target", 100*(*result.holdout.WAPE), 100*target)
	}
	if reason != "" {
		response.Warning += " Insufficient evidence for capacity changes because " + reason + "."
		response.Confidence = min(response.Confidence, 0.3)
	} else {
		// The sizing consumer reads this pointer. A measured coverage alone
		// must not authorize a forecast whose uncertainty or point error failed.
		response.Calibration.CalibratedCoverage = &result.holdout.Coverage
	}
	if response.FallbackReasons == nil {
		response.FallbackReasons = []string{}
	}
	for index := range response.ConfidenceIntervals {
		response.ConfidenceIntervals[index] = Interval{Lower: result.lower[index], Upper: result.upper[index]}
	}
	response.Validation = mustJSON(map[string]any{
		"partialSelectionFolds": result.partialSelection, "selectionTargets": result.scoredTargets, "historyPlan": result.plan, "intervalScore": result.intervalScore, "meanAbsoluteIntervalWidth": result.intervalWidth,
		"method": "rolling-origin", "origins": result.origins, "horizon": request.Horizon,
		"selectedModel": result.model, "baselineModel": result.baseline, "skill": result.skill, "candidates": result.scores, "holdout": result.holdout,
	})
	response.Seasonality = mustJSON(map[string]any{"dailyPeriod": result.daily, "weeklyPeriod": result.weekly})
	response.Anomalies = mustJSON(map[string]any{"method": fmt.Sprintf("training values beyond the median ± %.0f robust deviations are clipped for fitting; scores use the raw values", winsorizeMADs), "clipped": result.clipped})
	response.DataQuality = mustJSON(map[string]any{"samples": len(values), "observed": len(values) - interpolated, "offGrid": jitter, "merged": merged, "interpolated": interpolated, "dropped": dropped})
	return response, nil
}

// Backtest replays the series from past origins: each forecast is made from
// the history before its origin and scored against what followed, next to
// a seasonal-naive baseline.
func (engine *Engine) Backtest(ctx context.Context, request BacktestRequest) (BacktestResponse, error) {
	release, err := engine.acquire(ctx)
	if err != nil {
		return BacktestResponse{}, err
	}
	defer release()
	level, interval, err := validateCommon(request.Horizon, request.IntervalSeconds, request.Resource, request.ConfidenceLevel)
	if err != nil {
		return BacktestResponse{}, err
	}
	if request.Origins < 1 || request.Origins > maximumOrigins {
		return BacktestResponse{}, rejected("origins must be between 1 and %d", maximumOrigins)
	}
	values, _, _, err := prepare(request.Samples, request.Timestamps, interval)
	if err != nil {
		return BacktestResponse{}, err
	}
	if len(values)-request.Origins*request.Horizon < max(minimumHistory, request.Horizon) {
		return BacktestResponse{}, rejected("a backtest of %d origins of %d steps needs at least %d samples", request.Origins, request.Horizon, max(minimumHistory, request.Horizon)+request.Origins*request.Horizon)
	}
	response := BacktestResponse{Method: "rolling-origin", Horizon: request.Horizon, NominalCoverage: level, GeneratedAt: engine.now().UTC(),
		Warning: "Each origin is forecast only from the history before it, with the same model selection as live forecasts."}
	var actual, predicted, lower, upper, baseline []float64
	daily, weekly := period(24*time.Hour, interval), period(7*24*time.Hour, interval)
	for origin := request.Origins; origin >= 1; origin-- {
		if err := ctx.Err(); err != nil {
			return BacktestResponse{}, fmt.Errorf("%w: %v", ErrBusy, err)
		}
		cut := len(values) - origin*request.Horizon
		train, future := values[:cut], values[cut:cut+request.Horizon]
		if err := checkCoverage(train); err != nil {
			return BacktestResponse{}, err
		}
		if measuredCount(train) < request.Horizon {
			return BacktestResponse{}, fmt.Errorf("%w: too few measured training samples at origin %d", ErrInsufficientHistory, cut)
		}
		if !observed(future) {
			return BacktestResponse{}, rejected("the evaluation window at index %d has missing observations", cut)
		}
		result := forecastResource(train, request.Horizon, interval, level, request.Resource)
		reference := baselineFor(fillTraining(train), daily, weekly)(request.Horizon)
		response.Origins = append(response.Origins, BacktestOrigin{
			OriginIndex: cut, Model: result.model, Calibrated: result.calibration != nil && result.calibration.Calibrated,
			Score: score(future, result.predictions, result.lower, result.upper, reference),
		})
		actual, predicted = append(actual, future...), append(predicted, result.predictions...)
		lower, upper, baseline = append(lower, result.lower...), append(upper, result.upper...), append(baseline, reference...)
		if origin == 1 {
			for index := range future {
				response.Points = append(response.Points, BacktestPoint{
					Index: cut + index, Actual: future[index], Predicted: result.predictions[index],
					Lower: result.lower[index], Upper: result.upper[index], Baseline: reference[index],
				})
			}
		}
	}
	response.Overall = score(actual, predicted, lower, upper, baseline)
	return response, nil
}

func validateCommon(horizon, intervalSeconds int, resource string, level float64) (float64, time.Duration, error) {
	switch {
	case horizon < 1 || horizon > maximumHorizon:
		return 0, 0, rejected("horizon must be between 1 and %d steps", maximumHorizon)
	case int64(intervalSeconds) > math.MaxInt64/int64(time.Second):
		return 0, 0, rejected("sampling interval is too large")
	case intervalSeconds < 1:
		return 0, 0, rejected("the sampling interval must be at least one second")
	case resource != "cpu" && resource != "memory":
		return 0, 0, rejected("resource must be cpu or memory")
	case !(level > 0.5 && level < 1):
		return 0, 0, rejected("the confidence level must be between 0.5 and 1")
	}
	return level, time.Duration(intervalSeconds) * time.Second, nil
}

// prepare aligns measured peaks and drops history before the last long gap.
// Keep short gaps missing here. Each fold fills only its own training prefix,
// and missing targets are never treated as observations.
func prepare(samples []float64, timestamps []time.Time, interval time.Duration) (values []float64, interpolated, dropped int, err error) {
	if len(samples) < minimumHistory {
		return nil, 0, 0, fmt.Errorf("%w: at least %d samples are required, got %d", ErrInsufficientHistory, minimumHistory, len(samples))
	}
	if len(samples) > maximumHistory {
		return nil, 0, 0, rejected("at most %d samples are accepted", maximumHistory)
	}
	for _, value := range samples {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return nil, 0, 0, rejected("samples must be finite and not negative")
		}
	}
	if len(timestamps) == 0 {
		return append([]float64(nil), samples...), 0, 0, nil
	}
	if len(timestamps) != len(samples) {
		return nil, 0, 0, rejected("timestamps and samples differ in length")
	}
	first := timestamps[0]
	span := timestamps[len(timestamps)-1].Sub(first)
	if span < 0 || span/interval > 2*maximumHistory {
		return nil, 0, 0, rejected("timestamps must be ascending and span at most %d intervals", 2*maximumHistory)
	}
	grid := make([]float64, int(math.Round(float64(span)/float64(interval)))+1)
	for index := range grid {
		grid[index] = math.NaN()
	}
	for index, at := range timestamps {
		if index > 0 && !at.After(timestamps[index-1]) {
			return nil, 0, 0, rejected("timestamps must be strictly ascending")
		}
		slot := int(math.Round(float64(at.Sub(first)) / float64(interval)))
		// Two samples in one slot keep the larger: these series are peaks.
		if math.IsNaN(grid[slot]) || samples[index] > grid[slot] {
			grid[slot] = samples[index]
		}
	}
	start := 0
	for index := 0; index < len(grid); {
		if !math.IsNaN(grid[index]) {
			index++
			continue
		}
		end := index
		for end < len(grid) && math.IsNaN(grid[end]) {
			end++
		}
		if end-index > interpolateSteps {
			start = end
			interpolated = 0
		} else {
			interpolated += end - index
		}
		index = end
	}
	values = grid[start:]
	if err := checkCoverage(values); err != nil {
		return nil, 0, 0, err
	}
	return values, interpolated, start, nil
}

func observed(window []float64) bool {
	for _, x := range window {
		if math.IsNaN(x) {
			return false
		}
	}
	return true
}

// fillTraining bridges short interior gaps using only this prefix. If a
// gap straddles the origin, its unavailable right endpoint cannot be used.
func fillTraining(train []float64) []float64 {
	if observed(train) {
		return train
	}
	out := append([]float64(nil), train...)
	for i := 0; i < len(out); {
		if !math.IsNaN(out[i]) {
			i++
			continue
		}
		end := i + 1
		for end < len(out) && math.IsNaN(out[end]) {
			end++
		}
		before := out[i-1] // prepare always starts at an observation.
		after := before
		if end < len(out) {
			after = out[end]
		}
		for k := i; k < end; k++ {
			fraction := float64(k-i+1) / float64(end-i+1)
			out[k] = before + fraction*(after-before)
		}
		i = end
	}
	return out
}

// period is the number of samples in one season, or 0 when the season is
// not a whole number of at least two intervals.
func period(season, interval time.Duration) int {
	if interval <= 0 || season%interval != 0 || season/interval < 2 {
		return 0
	}
	return int(season / interval)
}

// season is the shortest seasonal cycle the sampling interval can show: a
// day for sub-daily samples, a week for daily ones, or none.
func season(daily, weekly int) (name string, length int) {
	switch {
	case daily >= 2:
		return "daily", daily
	case weekly >= 2:
		return "weekly", weekly
	}
	return "", 0
}

// baselineName is the seasonal-naive baseline every model must beat, or
// naive when the history holds fewer than two seasons.
func baselineName(n, daily, weekly int) string {
	if name, length := season(daily, weekly); length >= 2 && n >= 2*length {
		return "seasonal_naive_" + name
	}
	return "naive"
}

func baselineFor(train []float64, daily, weekly int) predictor {
	if _, length := season(daily, weekly); baselineName(len(train), daily, weekly) != "naive" {
		return seasonalNaive(length)(train)
	}
	return fitNaive(train)
}

// winsorize clips values far from the median so one spike or dropout does
// not dominate a fit. It returns the clipped copy and how many changed.
func winsorize(values []float64) ([]float64, int) {
	center := median(values)
	deviations := make([]float64, len(values))
	for index, value := range values {
		deviations[index] = math.Abs(value - center)
	}
	spread := 1.4826 * median(deviations)
	out := append([]float64(nil), values...)
	if spread == 0 {
		return out, 0
	}
	low, high, clipped := center-winsorizeMADs*spread, center+winsorizeMADs*spread, 0
	for index, value := range out {
		if value < low || value > high {
			out[index] = math.Min(math.Max(value, low), high)
			clipped++
		}
	}
	return out, clipped
}

// forecastSeries partitions time before examining data: prefix, selection,
// calibration, then one evaluation horizon. Incomplete targets stay in their
// own partitions. Refit the chosen model through the latest observation only
// after measuring the untouched horizon.
func forecastSeries(values []float64, h int, interval time.Duration, level float64) run {
	return forecastResource(values, h, interval, level, "cpu")
}

func forecastResource(values []float64, h int, interval time.Duration, level float64, resource string) run {
	n := len(values)
	plan := historyPlan(n, h, level)
	result := run{daily: period(24*time.Hour, interval), weekly: period(7*24*time.Hour, interval), plan: plan}
	holdoutStart := n - h
	type fold struct{ train, actual []float64 }
	var selection []fold
	firstCalibration := plan.TrainingSamples + plan.SelectionFolds*h
	for cut := plan.TrainingSamples; cut < firstCalibration; cut += h {
		actual := values[cut : cut+h]
		// Keep the original lead times. Only selection may use a partial
		// target block. Calibration and holdout still require every point.
		count := measuredCount(actual)
		if count*5 >= 4*h && measuredCount(values[:cut])*5 >= 4*cut {
			if count < h {
				result.partialSelection++
			}
			result.scoredTargets += count
			train, _ := winsorize(fillTraining(values[:cut]))
			selection = append(selection, fold{train, actual})
		}
	}
	result.origins = len(selection)
	result.plan.SelectionFolds = len(selection) - result.partialSelection
	result.plan.CalibrationFolds = 0
	result.plan.EvaluationFolds = 0
	if len(selection) == 0 {
		full := fillTraining(values)
		fit, clipped := winsorize(full)
		result.clipped = clipped
		if holdoutStart < max(minimumTraining, h) || !observed(values[holdoutStart:]) {
			return fallbackForecast(result, full, fit, h, level)
		}
		// With a single evaluation block, a fixed baseline can be scored.
		// Do not use that block to learn the interval being evaluated.
		result.baseline = baselineName(holdoutStart, result.daily, result.weekly)
		result.model = result.baseline
		fitBaseline := fitNaive
		if result.model != "naive" {
			_, length := season(result.daily, result.weekly)
			fitBaseline = seasonalNaive(length)
		}
		train, _ := winsorize(fillTraining(values[:holdoutStart]))
		pred := fitBaseline(train)(h)
		low, high := differenceOffsets(train, h, level, 1)
		lower, upper := applyOffsets(pred, low, high)
		evaluateHoldout(&result, values[holdoutStart:], pred, lower, upper, pred, level)
		result.predictions = clampZero(fitBaseline(fit)(h))
		result.lower, result.upper = applyOffsets(result.predictions, low, high)
		result.calibration = &Calibration{Method: "fixed baseline without independent calibration", NominalCoverage: level, Factor: 1}
		return result
	}
	oldest := len(selection[0].train)
	result.baseline = baselineName(oldest, result.daily, result.weekly)
	var best model
	bestMAE := math.Inf(1)
	models := candidates(result.daily, result.weekly)
	if resource == "memory" {
		models = append(models, model{name: "robust_memory_trend", minHistory: minimumTraining, fit: fitMemoryTrend})
	}
	for _, candidate := range models {
		if candidate.minHistory > oldest {
			continue
		}
		var actual, predicted []float64
		for _, f := range selection {
			prediction := clampZero(candidate.fit(f.train)(h))
			for lead, y := range f.actual {
				if !math.IsNaN(y) {
					actual = append(actual, y)
					predicted = append(predicted, prediction[lead])
				}
			}
		}
		metrics := score(actual, predicted, predicted, predicted, predicted)
		result.scores = append(result.scores, candidateScore{Model: candidate.name, MAE: metrics.MAE, RMSE: metrics.RMSE, WAPE: metrics.WAPE})
		if best.fit == nil || metrics.MAE < bestMAE {
			best, bestMAE = candidate, metrics.MAE
		}
	}
	result.model = best.name
	// Only the already selected model sees these residuals. Each training
	// prefix is filled and clipped independently of its subsequent targets.
	var errorsByOrigin [][]float64
	for cut := firstCalibration; cut < holdoutStart; cut += h {
		actual := values[cut : cut+h]
		if !observed(actual) {
			continue
		}
		train, _ := winsorize(fillTraining(values[:cut]))
		errorsByOrigin = append(errorsByOrigin, residuals(actual, clampZero(best.fit(train)(h))))
	}
	result.plan.CalibrationFolds = len(errorsByOrigin)
	// Do not promote a partially observed plan to capacity evidence just
	// because its remaining residuals happen to support the requested rank.
	qualified := observed(values) && len(selection) == validationOrigins && len(errorsByOrigin) == plan.CalibrationFolds &&
		len(errorsByOrigin) >= minimumCalibrationFolds && supportedTails(len(errorsByOrigin)*h, level)
	var low, high []float64
	method := "training differences only, insufficient disjoint calibration blocks"
	if qualified {
		low, high = intervalOffsets(errorsByOrigin, h, level)
		method = fmt.Sprintf("lead-time quantiles from %d disjoint origins after model selection", len(errorsByOrigin))
	} else {
		low, high = differenceOffsets(selection[0].train, h, level, 1)
	}
	result.calibration = &Calibration{Method: method, NominalCoverage: level, Factor: 1}
	if actual := values[holdoutStart:]; observed(actual) {
		train := fillTraining(values[:holdoutStart])
		fit, _ := winsorize(train)
		prediction := clampZero(best.fit(fit)(h))
		lower, upper := applyOffsets(prediction, low, high)
		reference := fitNaive(train)(h)
		if result.baseline != "naive" {
			reference = baselineFor(train, result.daily, result.weekly)(h)
		}
		evaluateHoldout(&result, actual, prediction, lower, upper, reference, level)
		result.calibration.EvaluationSamples = len(actual)
		result.calibration.HeldOutCoverage = &result.holdout.Coverage
		result.calibration.Calibrated = qualified
	}
	fit, clipped := winsorize(fillTraining(values))
	result.clipped = clipped
	result.predictions = clampZero(best.fit(fit)(h))
	result.lower, result.upper = applyOffsets(result.predictions, low, high)
	return result
}

func evaluateHoldout(result *run, actual, predicted, lower, upper, reference []float64, level float64) {
	evaluation := score(actual, predicted, lower, upper, reference)
	result.holdout = &evaluation
	result.skill = evaluation.Skill
	result.plan.EvaluationFolds = 1
	// Proper interval score penalizes wide intervals and charges 2/alpha
	// times the distance of a miss, in the units of the input series.
	var width, miss float64
	for i, y := range actual {
		width += upper[i] - lower[i]
		miss += math.Max(0, math.Max(lower[i]-y, y-upper[i]))
	}
	absWidth := width / float64(len(actual))
	intervalScore := (width + 2*miss/(1-level)) / float64(len(actual))
	result.intervalWidth = &absWidth
	result.intervalScore = &intervalScore
}

func residuals(actual, prediction []float64) []float64 {
	errs := make([]float64, len(actual))
	for i, v := range actual {
		errs[i] = v - prediction[i]
	}
	return errs
}

// fallbackForecast serves a series too short to validate: a naive model
// with intervals from its own one-step errors, reported as uncalibrated.
func fallbackForecast(result run, values, fitValues []float64, h int, level float64) run {
	n := len(values)
	result.baseline = baselineName(n, result.daily, result.weekly)
	result.model = result.baseline
	result.fallback = []string{fmt.Sprintf("no complete evaluation block for a %d-step horizon in %d samples. The %s forecast has unmeasured accuracy", h, n, result.model)}
	result.predictions = clampZero(baselineFor(fitValues, result.daily, result.weekly)(h))
	lag := 1
	if _, length := season(result.daily, result.weekly); result.model != "naive" {
		lag = length
	}
	low, high := differenceOffsets(values, h, level, lag)
	result.lower, result.upper = applyOffsets(result.predictions, low, high)
	result.calibration = &Calibration{Method: fmt.Sprintf("%d-step training differences, unvalidated", lag), NominalCoverage: level, Factor: 1}
	return result
}

func differenceOffsets(values []float64, h int, level float64, lag int) (low, high []float64) {
	differences := make([]float64, 0, len(values)-lag)
	for i := lag; i < len(values); i++ {
		differences = append(differences, math.Abs(values[i]-values[i-lag]))
	}
	spread := quantile(differences, level)
	low, high = make([]float64, h), make([]float64, h)
	for k := range h {
		width := spread * math.Sqrt(float64(k/lag+1))
		low[k], high[k] = -width, width
	}
	return low, high
}

// intervalOffsets turns past forecast errors into lower and upper offsets
// for each step. Steps are grouped in up to four ranges so each quantile
// rests on several errors, and the interval never narrows further ahead.
// The quantiles are conformal: order statistics at ranks that, for
// exchangeable errors, cover at least the nominal share, instead of
// interpolated quantiles that cover less when errors are few.
func intervalOffsets(errorsByOrigin [][]float64, h int, level float64) (low, high []float64) {
	buckets := min(4, h)
	// A single residual in either tail makes a per-lead quantile close
	// to an extreme. Split the horizon only when even the shortest bin
	// expects five misses in each tail. The finite-rank check still
	// applies to the pooled cohort when it is too small to subdivide.
	for buckets > 1 && float64((h/buckets)*len(errorsByOrigin))*(1-level) < 10 {
		buckets--
	}
	low, high = make([]float64, h), make([]float64, h)
	widestLow, widestHigh := 0.0, 0.0
	for bucket := range buckets {
		from, to := bucket*h/buckets, (bucket+1)*h/buckets
		var errs []float64
		for _, origin := range errorsByOrigin {
			errs = append(errs, origin[from:to]...)
		}
		lowTail, highTail := conformalBounds(errs, level)
		widestLow = math.Min(widestLow, math.Min(0, lowTail))
		widestHigh = math.Max(widestHigh, math.Max(0, highTail))
		for step := from; step < to; step++ {
			low[step], high[step] = widestLow, widestHigh
		}
	}
	return low, high
}

func applyOffsets(predictions, low, high []float64) (lower, upper []float64) {
	lower, upper = make([]float64, len(predictions)), make([]float64, len(predictions))
	for index, value := range predictions {
		lower[index] = math.Max(0, value+low[index])
		upper[index] = value + high[index]
	}
	return lower, upper
}

func clampZero(values []float64) []float64 {
	for index, value := range values {
		values[index] = math.Max(0, value)
	}
	return values
}

// confidence summarizes, from 0 to 1, how much the forecast has earned:
// half for existing, the rest for beating the seasonal-naive baseline,
// scaled by how well its intervals covered held-out data.
func confidence(result run, level float64) float64 {
	if len(result.fallback) > 0 {
		return 0.2
	}
	skill := 0.0
	if result.skill != nil {
		skill = math.Max(0, math.Min(1, *result.skill))
	}
	value := 0.5 + 0.5*skill
	if calibration := result.calibration; calibration != nil && calibration.HeldOutCoverage != nil {
		value *= math.Min(1, *calibration.HeldOutCoverage/level)
	} else {
		value *= 0.6
	}
	return round(value, 2)
}

// score compares a forecast with what happened. Like the dashboard's
// backtest view expects, sMAPE, MAPE, WAPE, and coverage are fractions, and
// the interval width is relative to the mean actual value.
func score(actual, predicted, lower, upper, baseline []float64) Score {
	n := float64(len(actual))
	var absolute, squared, smape, absoluteActual, baselineAbsolute, width, inside float64
	var mape float64
	nonzero := 0
	for index, value := range actual {
		err := value - predicted[index]
		absolute += math.Abs(err)
		squared += err * err
		if denominator := math.Abs(value) + math.Abs(predicted[index]); denominator > 0 {
			smape += 2 * math.Abs(err) / denominator
		}
		if math.Abs(value) > 1e-12 {
			mape += math.Abs(err) / math.Abs(value)
			nonzero++
		}
		absoluteActual += math.Abs(value)
		baselineAbsolute += math.Abs(value - baseline[index])
		width += upper[index] - lower[index]
		if lower[index] <= value && value <= upper[index] {
			inside++
		}
	}
	result := Score{
		Totals:  ErrorTotals{Demand: absoluteActual, AbsoluteError: absolute, BaselineAbsoluteError: baselineAbsolute},
		Samples: len(actual), MAE: round(absolute/n, 9), RMSE: round(math.Sqrt(squared/n), 9), SMAPE: round(smape/n, 6),
		Coverage: round(inside/n, 6), MeanIntervalWidth: round(width/n/math.Max(absoluteActual/n, 1e-12), 6), BaselineMAE: round(baselineAbsolute/n, 9),
	}
	if nonzero > 0 {
		value := round(mape/float64(nonzero), 6)
		result.MAPE = &value
	}
	if absoluteActual > 0 {
		value := round(absolute/absoluteActual, 6)
		result.WAPE = &value
	}
	if baselineAbsolute/n > 1e-12 {
		value := round(1-absolute/baselineAbsolute, 6)
		result.Skill = &value
	}
	return result
}

func round(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}

func mustJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return encoded
}

// conformalBounds returns the order statistics that bound a two-sided
// interval at level: with n errors, the ceil((n+1)(1+level)/2)-th smallest
// above and the matching rank below. With too few errors for that rank it
// returns the extremes.
func conformalBounds(errs []float64, level float64) (low, high float64) {
	sorted := append([]float64(nil), errs...)
	sort.Float64s(sorted)
	n := len(sorted)
	rank := int(math.Ceil(float64(n+1) * (1 + level) / 2))
	if rank > n {
		return sorted[0], sorted[n-1]
	}
	return sorted[n-rank], sorted[rank-1]
}

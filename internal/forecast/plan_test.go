package forecast

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestIndependentCalibrationAndSelection(t *testing.T) {
	const n, h = 336, 24
	base := dailySeries(444, n, 0, .04)
	plan, err := PlanHistory(n, h, .9)
	if err != nil || plan.SelectionFolds != 3 || plan.CalibrationFolds != 6 || plan.EvaluationFolds != 1 || plan.TrainingSamples != 96 {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	first := forecastSeries(base, h, time.Hour, .9)
	other := append([]float64(nil), base...)
	// In RC15, these residuals were used to select AND calibrate the winner.
	for k := n - 2*h; k < n-h; k++ {
		other[k] += 80
	}
	second := forecastSeries(other, h, time.Hour, .9)
	if first.model != second.model || !reflect.DeepEqual(first.scores, second.scores) {
		t.Fatal("calibration shock leaked into model selection")
	}
	if math.Abs((first.upper[0]-first.predictions[0])-(second.upper[0]-second.predictions[0])) < .01 {
		t.Fatal("calibration fold was not used for interval widths")
	}
	// A score horizon can alter its own measured error, never fitted offsets.
	for k := n - h; k < n; k++ {
		base[k] += 500
	}
	last := forecastSeries(base, h, time.Hour, .9)
	for k := range h {
		if math.Abs((first.upper[k]-first.predictions[k])-(last.upper[k]-last.predictions[k])) > 1e-9 {
			t.Fatal("evaluation shock modified calibration")
		}
	}
}

func TestHistoryPlanningAccountsForValidationAndExternalWindows(t *testing.T) {
	const h = 288
	for _, v := range []struct{ n, selectN, calibN, evaluation int }{{0, 0, 0, 0}, {h, 0, 0, 0}, {2 * h, 0, 0, 1}, {3 * h, 1, 0, 1}, {7 * h, 3, 0, 1}, {8 * h, 3, 3, 1}} {
		p, err := PlanHistory(v.n, h, .9)
		if err != nil || p.SelectionFolds != v.selectN || p.CalibrationFolds != v.calibN || p.EvaluationFolds != v.evaluation || p.MinimumSelectionSamples+h != 4*h || p.MinimumCalibrationSamples+h != 9*h || p.MinimumForecastSamples != h || p.TrainingSamples+(v.selectN+v.calibN+v.evaluation)*h != v.n {
			t.Errorf("history %d gives %+v, %v", v.n, p, err)
		}
	}
	for _, v := range []struct {
		samples, h int
		level      float64
	}{{-1, 1, .9}, {1, 0, .9}, {maximumHistory + 1, 12, .9}, {1, maximumHorizon + 1, .9}, {10, 1, math.NaN()}} {
		if _, err := PlanHistory(v.samples, v.h, v.level); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
}

func TestInsufficientCalibrationIsNotCapacityEvidence(t *testing.T) {
	for _, x := range [][]float64{dailySeries(5, 6*24, 0, .01), make([]float64, 24*18)} {
		f := forecastOf(t, x, 24)
		if f.Calibration.CalibratedCoverage != nil || f.Confidence > .3 {
			t.Fatalf("unqualified evidence: %+v, confidence %v", f.Calibration, f.Confidence)
		}
	}
}

func TestMissingCalibrationDoesNotShiftSelection(t *testing.T) {
	const n, h = 14 * 24, 24
	clean := dailySeries(510, n, 0, .02)
	req := Request{Horizon: h, IntervalSeconds: hour, Resource: "memory", ConfidenceLevel: .90}
	for i, x := range clean {
		if i == n-2*h+1 {
			continue
		}
		req.Samples = append(req.Samples, x)
		req.Timestamps = append(req.Timestamps, time.Unix(int64(i*hour), 0))
	}
	f, err := NewEngine(1).Forecast(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Plan       HistoryPlan      `json:"historyPlan"`
		Candidates []candidateScore `json:"candidates"`
	}
	if err := json.Unmarshal(f.Validation, &v); err != nil {
		t.Fatal(err)
	}
	if v.Plan.CalibrationFolds != 5 || v.Plan.SelectionFolds != 3 || v.Plan.EvaluationFolds != 1 || !reflect.DeepEqual(v.Candidates, forecastResource(clean, h, time.Hour, .9, req.Resource).scores) {
		t.Fatalf("missing calibration data changed selection or disappeared: %+v", v)
	}
}

func TestMovingMedianFitsOnlyLast24Observations(t *testing.T) {
	values := make([]float64, 55)
	for i := range values {
		values[i] = 1e6
	}
	for i := range 24 {
		values[len(values)-24+i] = float64(i)
	}
	values[len(values)-1] = 1e6
	original := append([]float64(nil), values...)
	for _, model := range candidates(24, 168) {
		if model.name == "moving_median_24" {
			got := model.fit(values)(3)
			if model.minHistory != 24 || !reflect.DeepEqual(got, []float64{11.5, 11.5, 11.5}) || !reflect.DeepEqual(original, values) {
				t.Fatalf("moving median changed input or used the wrong window: got %v", got)
			}
			return
		}
	}
	t.Fatal("moving median unavailable for selection")
}

func TestIntervalScorePenalizesBothMissDirectionsAndWidth(t *testing.T) {
	var r run
	y := []float64{1, 4, 7}
	pred := []float64{3, 4, 5}
	evaluateHoldout(&r, y, pred, []float64{2, 3, 4}, []float64{4, 5, 6}, y, .9)
	// Width = 2. Two misses by one unit cost 2/alpha each.
	if r.intervalScore == nil || math.Abs(*r.intervalScore-(2+40.0/3)) > 1e-10 || r.intervalWidth == nil || *r.intervalWidth != 2 || r.holdout.Coverage != .333333 {
		t.Fatalf("interval score %+v, width %+v, holdout %+v", r.intervalScore, r.intervalWidth, r.holdout)
	}
	evaluateHoldout(&r, y, pred, []float64{0, 0, 0}, []float64{100, 100, 100}, y, .9)
	if *r.intervalScore != 100 || r.holdout.Coverage != 1 || r.holdout.MeanIntervalWidth < 1 {
		t.Fatal("a vacuous interval escaped the width penalty")
	}
}

func TestPlanRejectsUnsupportedTailRanksAndIncompleteFolds(t *testing.T) {
	for _, v := range []struct {
		h, n  int
		level float64
	}{
		{1, 63, .9}, {1, 0, .99}, {6, 24 + 15*6, .95}, {2160, 8 * 2160, .90},
	} {
		p, err := PlanHistory(maximumHistory, v.h, v.level)
		if err != nil || p.MinimumCalibrationSamples != v.n {
			t.Errorf("h=%d level=%v: plan %+v, err %v, want minimum %d", v.h, v.level, p, err, v.n)
		}
	}
	if supportedTails(18, .9) || !supportedTails(19, .9) {
		t.Fatal("invalid two-sided 90% tail rank")
	}
	for _, gap := range []int{97, 170, 315} {
		x := dailySeries(100, 336, 0, .02)
		x[gap] = math.NaN()
		r := forecastSeries(x, 24, time.Hour, .9)
		if r.calibration.Calibrated || r.calibration.CalibratedCoverage != nil {
			t.Errorf("missing observation at %d was counted as independent evidence: %+v", gap, r.plan)
		}
	}
}

func TestExactScoreRetainsBaselineAndZeroDemandNumerators(t *testing.T) {
	zeros, positives := []float64{0, 0}, []float64{1, 2}
	perfect := score(positives, positives, positives, positives, zeros)
	if perfect.WAPE == nil || *perfect.WAPE != 0 || perfect.Totals != (ErrorTotals{Demand: 3, BaselineAbsoluteError: 3}) {
		t.Fatalf("perfect predictions lost baseline evidence: %+v", perfect)
	}
	idle := score(zeros, positives, positives, positives, zeros)
	if idle.WAPE != nil || idle.Totals != (ErrorTotals{AbsoluteError: 3}) {
		t.Fatalf("zero-demand errors lost or divided by zero: %+v", idle)
	}
}

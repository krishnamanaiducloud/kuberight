package forecast

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestForecastSelectionExcludesNewestHorizon(t *testing.T) {
	const h = 24
	samples := dailySeries(61, 14*h, 0, 0.02)
	before := forecastOf(t, samples, h)
	for i := len(samples) - h; i < len(samples); i++ {
		samples[i] = 1000
	}
	after := forecastOf(t, samples, h)
	var original, changed struct {
		Selected   string           `json:"selectedModel"`
		Candidates []candidateScore `json:"candidates"`
	}
	if err := json.Unmarshal(before.Validation, &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after.Validation, &changed); err != nil {
		t.Fatal(err)
	}
	if len(original.Candidates) == 0 || !reflect.DeepEqual(original, changed) {
		t.Fatalf("a future shock changed model selection or candidate scores: %+v vs %+v", original, changed)
	}
	if before.Calibration.HeldOutCoverage == nil || after.Calibration.HeldOutCoverage == nil || *after.Calibration.HeldOutCoverage != 0 || *before.Calibration.HeldOutCoverage <= 0 {
		t.Fatalf("holdout outcome did not respond to the shock: %+v vs %+v", before.Calibration, after.Calibration)
	}
}

func TestForecastClipsEachFoldOnItsOwnTrainingValues(t *testing.T) {
	const n, h = 96, 12
	samples := make([]float64, n)
	for i := range samples {
		samples[i] = 1 + 0.02*float64(i%11)
	}
	for _, i := range []int{47, 59, 71} {
		samples[i] = 100
	}
	// The newest horizon is reserved for evaluation. The three earlier
	// origins each have a different median and deviation threshold.
	var total float64
	for _, cut := range []int{48, 60, 72} {
		prefix, _ := winsorize(samples[:cut])
		for _, actual := range samples[cut : cut+h] {
			total += math.Abs(prefix[cut-1] - actual)
		}
	}
	want := round(total/(3*h), 9)
	result := forecastSeries(samples, h, time.Hour, .9)
	for _, candidate := range result.scores {
		if candidate.Model == "naive" {
			if math.Abs(candidate.MAE-want) > 1e-9 {
				t.Fatalf("naive fold MAE %v, want %v from separate training prefixes", candidate.MAE, want)
			}
			return
		}
	}
	t.Fatal("missing naive baseline")
}

func TestForecastNeverScoresAnInterpolatedHoldout(t *testing.T) {
	values := dailySeries(62, 14*24, 0, .1)
	var req Request
	for i, value := range values {
		if i == len(values)-5 {
			continue
		}
		req.Samples = append(req.Samples, value)
		req.Timestamps = append(req.Timestamps, time.Unix(int64(i)*hour, 0))
	}
	req.Horizon, req.IntervalSeconds, req.Resource, req.ConfidenceLevel = 24, hour, "cpu", .9
	f, err := NewEngine(1).Forecast(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if f.Calibration.Calibrated || f.Calibration.HeldOutCoverage != nil || f.Calibration.EvaluationSamples != 0 {
		t.Fatalf("unobserved target reported as holdout evidence: %+v", f.Calibration)
	}
}

func TestBacktestDoesNotExtendPastTrainingHistory(t *testing.T) {
	_, err := NewEngine(1).Backtest(context.Background(), BacktestRequest{
		Samples: dailySeries(63, 128, 0, .02), Horizon: 80, Origins: 1, IntervalSeconds: hour, Resource: "cpu", ConfidenceLevel: .9,
	})
	if err == nil {
		t.Fatal("backtest accepted an 80-step forecast with only 48 observed training steps")
	}
}

func TestSelectionIncludesShortMovingMean(t *testing.T) {
	samples := dailySeries(888, 180, 0, .025)
	for _, m := range candidates(24, 168) {
		if m.name == "moving_mean_24" {
			got := m.fit(samples)(3)
			want := mean(samples[len(samples)-24:])
			if !reflect.DeepEqual(got, []float64{want, want, want}) {
				t.Fatalf("mean baseline: %v want %v", got, want)
			}
			return
		}
	}
	t.Fatal("stable workloads cannot select a 24-observation moving mean")
}

func TestShockAndIdleForecastsWarnOfInsufficientEvidence(t *testing.T) {
	for name, x := range map[string][]float64{"idle": make([]float64, 336), "shift": dailySeries(924, 336, 0, .04)} {
		if name == "shift" {
			for i := 312; i < len(x); i++ {
				x[i] = 1000
			}
		}
		response := forecastOf(t, x, 24)
		if !strings.Contains(response.Warning, "Insufficient") || response.Confidence > .3 {
			t.Fatalf("%s: confidence %v, warning %q", name, response.Confidence, response.Warning)
		}
	}
}

func TestBoundaryGapCannotReadFirstFutureSample(t *testing.T) {
	train := []float64{1, math.NaN(), 3, math.NaN()}
	values := append(train, 1e6)
	if got := fillTraining(values[:4]); !reflect.DeepEqual(got, []float64{1, 2, 3, 3}) {
		t.Fatalf("leaked across origin: %v", got)
	}
	if !math.IsNaN(values[1]) || !math.IsNaN(values[3]) {
		t.Fatal("imputation changed raw samples")
	}
}

package forecast

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

func memoryHistory(n, h int, skip func(int) bool) Request {
	r := Request{Resource: "memory", Horizon: h, IntervalSeconds: 15, ConfidenceLevel: .9}
	for i := 0; i < n; i++ {
		if skip(i) {
			continue
		}
		r.Samples = append(r.Samples, (40+math.Floor(.68*float64(i)))*(1<<20))
		r.Timestamps = append(r.Timestamps, time.Unix(int64(i*15), 0))
	}
	return r
}

func TestIncompleteMemoryForecasts(t *testing.T) {
	for _, h := range []int{12, 40, 120, 240} {
		n := max(60, 5*h)
		q := memoryHistory(n, h, func(i int) bool { return i%11 == 5 && i < n-1 })
		r, err := NewEngine(1).Forecast(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		var stats struct {
			Partial int `json:"partialSelectionFolds"`
			Targets int `json:"selectionTargets"`
		}
		if err = json.Unmarshal(r.Validation, &stats); err != nil {
			t.Fatal(err)
		}
		if stats.Partial == 0 || stats.Targets >= 3*h || r.Calibration.Calibrated || r.Calibration.CalibratedCoverage != nil || r.Confidence > .3 {
			t.Fatalf("h=%d: overstated evidence, %+v %+v", h, stats, r.Calibration)
		}
		last := q.Samples[len(q.Samples)-1]
		var mae, base float64
		for i, y := range r.Predictions {
			actual := (40 + math.Floor(.68*float64(n+i))) * (1 << 20)
			mae += math.Abs(actual - y)
			base += math.Abs(actual - last)
		}
		if mae >= base || r.Predictions[h-1] <= last {
			t.Fatalf("h=%d model %s did not improve over persistence", h, r.Model)
		}
	}
}
func TestGridCoverageAfterGapsAndMerges(t *testing.T) {
	for _, q := range []Request{
		memoryHistory(96, 12, func(i int) bool { return i%3 == 1 }),
		memoryHistory(110, 12, func(i int) bool { return i >= 55 && i <= 61 || i == 78 }),
		memoryHistory(50, 12, func(i int) bool { return false }),
	} {
		if len(q.Samples) == 50 {
			for i := range q.Timestamps {
				q.Timestamps[i] = time.Unix(int64(i*6), 0)
			}
		}
		if _, err := NewEngine(1).Forecast(context.Background(), q); !errors.Is(err, ErrInsufficientHistory) {
			t.Fatalf("sparse data accepted: %v", err)
		}
	}
	q := memoryHistory(80, 12, func(i int) bool { return false })
	q.Timestamps[5] = q.Timestamps[4].Add(time.Second)
	q.Samples[5] = 999 << 20
	x, _, _, err := prepare(q.Samples, q.Timestamps, 15*time.Second)
	if err != nil || x[4] != 999<<20 || !math.IsNaN(x[5]) {
		t.Fatal("same-slot peak not preserved")
	}
	r, err := NewEngine(1).Forecast(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var g struct{ Observed, Merged, OffGrid, Interpolated int }
	if json.Unmarshal(r.DataQuality, &g) != nil || g.Merged != 1 || g.Observed != 79 || g.Interpolated != 1 || g.OffGrid != 1 || r.Confidence > .3 {
		t.Fatalf("misleading grid diagnostics %s", r.DataQuality)
	}
}
func TestPartialMemorySelectionNeverScoresMissingOrHoldout(t *testing.T) {
	q := memoryHistory(60, 12, func(i int) bool { return i == 16 || i == 27 || i == 41 || i == 49 })
	f := func() Response {
		r, e := NewEngine(1).Forecast(context.Background(), q)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a := f()
	if a.Calibration.HeldOutCoverage != nil || a.Calibration.EvaluationSamples != 0 {
		t.Fatal("incomplete holdout scored")
	}
	var stats map[string]any
	if json.Unmarshal(a.Validation, &stats) != nil || stats["selectionTargets"] != float64(22) || stats["partialSelectionFolds"] != float64(2) || stats["holdout"] != nil {
		t.Fatalf("wrong denominators: %s", a.Validation)
	}
	for i := len(q.Samples) - 11; i < len(q.Samples); i++ {
		q.Samples[i] = 1 << 30
	}
	b := f()
	if string(a.Validation) != string(b.Validation) {
		t.Fatal("holdout changed selection")
	}
}
func TestMemoryFlatAndFallingWithGaps(t *testing.T) {
	for _, rate := range []float64{0, -1} {
		q := memoryHistory(180, 30, func(i int) bool { return i%11 == 5 })
		for i, at := range q.Timestamps {
			q.Samples[i] = (256 + rate*float64(at.Unix()/15)) * (1 << 20)
		}
		r, e := NewEngine(1).Forecast(context.Background(), q)
		if e != nil {
			t.Fatal(e)
		}
		diff := r.Predictions[29] - q.Samples[len(q.Samples)-1]
		if rate == 0 && diff != 0 || rate < 0 && diff >= 0 {
			t.Fatalf("unexpected direction %v", diff)
		}
	}
}

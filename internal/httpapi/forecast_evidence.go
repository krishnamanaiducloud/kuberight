package httpapi

import (
	"time"

	"github.com/kuberight/kuberight/internal/forecast"
	"github.com/kuberight/kuberight/internal/usage"
)

// forecastEvidence reports grid capacity separately from the fitted model's
// validation. Its dates require a continuous future stream. A nil date means
// the configured lookback cannot fit even a single such origin.
type forecastEvidence struct {
	forecast.HistoryPlan
	HistorySeconds       int64      `json:"historySeconds"`
	BucketWarmupSeconds  int64      `json:"bucketWarmupSeconds"`
	ObservedPoints       int        `json:"observedPoints"`
	ExpectedPoints       int        `json:"expectedPoints"`
	MissingSlots         int        `json:"missingSlots"`
	ContiguousPoints     int        `json:"contiguousPoints"`
	StepSeconds          int64      `json:"stepSeconds"`
	HorizonSteps         int        `json:"horizonSteps"`
	WindowEnd            time.Time  `json:"windowEnd"`
	FirstSelectionScore  *time.Time `json:"firstSelectionScore,omitempty"`
	FirstCalibratedScore *time.Time `json:"firstCalibratedScore,omitempty"`
}

func forecastEvidenceFor(w usage.Window, points []usage.Point, horizon int, level float64) (forecastEvidence, error) {
	expected := int(w.Duration/w.Step) + 1
	slots := make([]bool, expected)
	observed := 0
	for _, p := range points {
		age := w.End.Sub(p.Timestamp)
		if age < 0 || age > w.Duration || age%w.Step != 0 {
			continue
		}
		i := int(age / w.Step)
		if !slots[i] {
			slots[i] = true
			observed++
		}
	}
	contiguous := 0
	for contiguous < expected && slots[contiguous] {
		contiguous++
	}
	plan, err := forecast.PlanHistory(contiguous, horizon, level)
	if err != nil {
		return forecastEvidence{}, err
	}
	first := func(need int) *time.Time {
		if need == 0 || need > expected {
			return nil
		}
		// Each external score observes another whole horizon after freezing.
		score := w.End.Add(time.Duration(max(0, need-contiguous)+horizon) * w.Step)
		return &score
	}
	return forecastEvidence{HistoryPlan: plan, HistorySeconds: int64(w.Duration / time.Second), BucketWarmupSeconds: int64(w.Step / time.Second), ExpectedPoints: expected, ObservedPoints: observed, MissingSlots: expected - observed,
		ContiguousPoints: contiguous, StepSeconds: int64(w.Step / time.Second), HorizonSteps: horizon, WindowEnd: w.End,
		FirstSelectionScore: first(plan.MinimumSelectionSamples), FirstCalibratedScore: first(plan.MinimumCalibrationSamples)}, nil
}

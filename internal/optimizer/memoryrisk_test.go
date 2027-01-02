package optimizer

import (
	"math"
	"testing"
)

func TestMemoryRiskEstimatesLinearLimitCrossingAndLabelsTrendOnly(t *testing.T) {
	input := baseInput()
	input.SampleIntervalSeconds = 3600
	input.CPUSamplesMilli = samples(8*24, 100)
	input.MemorySamplesBytes = make([]float64, 8*24)
	for index := range input.MemorySamplesBytes {
		input.MemorySamplesBytes[index] = float64(300<<20) + float64(index)*(20<<20)/24
	}
	recommendation, err := Recommend(input)
	if err != nil {
		t.Fatal(err)
	}
	risk := recommendation.Assessment.MemoryRisk
	if risk.GrowthClassification != "suspicious_growth" || risk.GrowthConfidence != "high" || risk.GrowthSeverity != "warning" {
		t.Fatalf("growth classification = %+v", risk)
	}
	if risk.LimitStatus != "estimated_linear_crossing" || risk.TimeToLimitSeconds == nil || risk.FastBoundSeconds == nil || risk.SlowBoundSeconds == nil {
		t.Fatalf("limit estimate unavailable: %+v", risk)
	}
	if *risk.FastBoundSeconds > *risk.TimeToLimitSeconds || *risk.TimeToLimitSeconds > *risk.SlowBoundSeconds {
		t.Fatalf("crossing estimate is outside its slope-derived bounds: %+v", risk)
	}
	if math.Abs(risk.GrowthBytesPerDay-float64(20<<20)) > 1 || risk.ObservationSeconds != int64((8*24-1)*3600) {
		t.Fatalf("growth evidence inaccurate: %+v", risk)
	}
	if risk.Model != "linear_working_set_trend" || len(risk.Limitations) == 0 {
		t.Fatalf("model/limitations missing: %+v", risk)
	}
	if recommendation.MemoryRequestBytes < input.MemoryRequestsBytes {
		t.Fatalf("growing memory was reduced: %d < %d", recommendation.MemoryRequestBytes, input.MemoryRequestsBytes)
	}
}

func TestMemoryRiskDoesNotPredictWithoutDefensibleEvidence(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
		status string
	}{
		{name: "no configured limit", mutate: func(input *Input) { input.MemoryLimitBytes = 0 }, status: "no_limit_configured"},
		{name: "flat samples", mutate: func(input *Input) { input.MemorySamplesBytes = samples(7*24, 400<<20) }, status: "no_significant_growth"},
		{name: "restart boundary", mutate: func(input *Input) { input.ObservedContainerRestarts = 1 }, status: "history_discontinuous"},
		{name: "recent rollout", mutate: func(input *Input) { input.RecentRollout = true }, status: "history_discontinuous"},
		{name: "incomplete replica coverage", mutate: func(input *Input) { input.ReplicaCoverage = &ReplicaCoverage{Complete: false} }, status: "insufficient_data"},
		{name: "oom with incomplete coverage", mutate: func(input *Input) {
			input.ObservedOOMKills = 1
			input.ReplicaCoverage = &ReplicaCoverage{Complete: false}
		}, status: "oom_observed"},
		{name: "recent oom", mutate: func(input *Input) { input.ObservedOOMKills = 1 }, status: "oom_observed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := baseInput()
			input.SampleIntervalSeconds = 3600
			input.CPUSamplesMilli = samples(7*24, 100)
			input.MemorySamplesBytes = make([]float64, 7*24)
			for index := range input.MemorySamplesBytes {
				input.MemorySamplesBytes[index] = float64(300<<20) + float64(index)*(20<<20)/24
			}
			test.mutate(&input)
			recommendation, err := Recommend(input)
			if err != nil {
				t.Fatal(err)
			}
			risk := recommendation.Assessment.MemoryRisk
			if risk.LimitStatus != test.status {
				t.Fatalf("status = %s, want %s (%+v)", risk.LimitStatus, test.status, risk)
			}
			if risk.TimeToLimitSeconds != nil {
				t.Fatalf("unsupported case produced a time-to-limit: %+v", risk)
			}
		})
	}
}

func TestMemoryRiskRequiresAtLeastAFullDayOfGrowthHistory(t *testing.T) {
	input := baseInput()
	input.SampleIntervalSeconds = 3600
	input.CPUSamplesMilli = samples(23, 100)
	input.MemorySamplesBytes = make([]float64, 23)
	for index := range input.MemorySamplesBytes {
		input.MemorySamplesBytes[index] = float64(300<<20) + float64(index)*(20<<20)/24
	}
	recommendation, err := Recommend(input)
	if err != nil {
		t.Fatal(err)
	}
	risk := recommendation.Assessment.MemoryRisk
	if risk.LimitStatus == "estimated_linear_crossing" || risk.TimeToLimitSeconds != nil {
		t.Fatalf("less than one day of evidence produced a forecast: %+v", risk)
	}
}

func TestSignalAvailabilityPreservesMeasuredZero(t *testing.T) {
	input := baseInput()
	input.ObservedCPUThrottlingAvailable = true
	input.ObservedCPUPressureAvailable = true
	input.ObservedMemoryPressureAvailable = true
	input.ObservedOOMAvailable = true
	recommendation, err := Recommend(input)
	if err != nil {
		t.Fatal(err)
	}
	if !recommendation.CPUThrottlingAvailable || !recommendation.CPUPressureAvailable || !recommendation.MemoryPressureAvailable {
		t.Fatalf("measured zero signals reported unavailable: throttle=%v cpuPSI=%v memoryPSI=%v", recommendation.CPUThrottlingAvailable, recommendation.CPUPressureAvailable, recommendation.MemoryPressureAvailable)
	}
	if !recommendation.Assessment.MemoryRisk.MemoryPressureAvailable || recommendation.Assessment.MemoryRisk.MemoryPressurePeakRatio != 0 {
		t.Fatalf("memory PSI zero was not preserved: %+v", recommendation.Assessment.MemoryRisk)
	}
	if !recommendation.Assessment.MemoryRisk.OOMHistoryAvailable {
		t.Fatalf("verified zero-OOM history was reported unavailable: %+v", recommendation.Assessment.MemoryRisk)
	}

	missing, err := Recommend(baseInput())
	if err != nil {
		t.Fatal(err)
	}
	if missing.CPUThrottlingAvailable || missing.CPUPressureAvailable || missing.MemoryPressureAvailable || missing.Assessment.MemoryRisk.MemoryPressureAvailable {
		t.Fatal("missing signal families were represented as measured zeros")
	}
	if missing.Assessment.MemoryRisk.OOMHistoryAvailable {
		t.Fatal("missing OOM history was reported as measured zero")
	}
}

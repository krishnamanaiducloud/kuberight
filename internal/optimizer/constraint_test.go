package optimizer

import (
	"strings"
	"testing"
)

func TestSevereCPUConstraintHoldsCrossResourceCuts(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		mean, peak, pressure float64
	}{
		{"sustained quota", .25, 0, 0},
		{"repeated peak throttling", 0, .50, 0},
		{"sustained wait", 0, 0, .20},
		{"combined saturation", .797, .905, .321},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, level := range []string{"medium", "high"} {
				input := steadyInput()
				input.Criticality = level
				input.ObservedCPUThrottlingRatio = tc.mean
				input.ObservedCPUThrottlingPeakRatio = tc.peak
				input.ObservedCPUPressureRatio = tc.pressure
				rec := mustRecommend(t, input)
				if ok, why := rec.Approvable(); ok || rec.Assessment.Status != StatusHold || !strings.Contains(why, "Severe CPU constraint") {
					t.Errorf("%s: unsafe approval status %s (%s)", level, rec.Assessment.Status, why)
				}
				if rec.MemoryRequestBytes < input.MemoryRequestsBytes || rec.MemoryLimitBytes < input.MemoryLimitBytes || rec.Assessment.ExpectedSavings.MemoryBytes > 0 {
					t.Errorf("%s: cut memory while CPU demand was constrained: %d / %d", level, rec.MemoryRequestBytes, rec.MemoryLimitBytes)
				}
				if rec.CPURequestMilli <= input.CPURequestsMilli && rec.CPULimitMilli <= input.CPULimitMilli {
					t.Errorf("%s: lost protective CPU increase", level)
				}
				if len(rec.Candidates) == 0 {
					t.Error("no comparison profiles")
				}
				for _, candidate := range rec.Candidates {
					if candidate.Status == StatusRecommend || candidate.MemoryRequestBytes < input.MemoryRequestsBytes || candidate.MemoryLimitBytes < input.MemoryLimitBytes {
						t.Errorf("%s: unsafe %s profile", level, candidate.Profile)
					}
				}
			}
		})
	}
}

func TestIsolatedThrottleSpikePreservesIndependentMemorySizing(t *testing.T) {
	input := steadyInput()
	baseline := mustRecommend(t, input)
	input.ObservedCPUThrottlingMaxRatio = .8
	result := mustRecommend(t, input)
	if result.MemoryRequestBytes != baseline.MemoryRequestBytes || result.MemoryLimitBytes != baseline.MemoryLimitBytes || result.MemoryRequestBytes >= input.MemoryRequestsBytes {
		t.Fatal("a single spike should not be treated as sustained CPU saturation")
	}
	if result.CPURequestMilli < input.CPURequestsMilli {
		t.Fatal("isolated severe peak lost CPU protection")
	}
}

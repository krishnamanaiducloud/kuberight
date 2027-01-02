package optimizer

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTrueMaxProtectsRareThrottling(t *testing.T) {
	in := steadyInput()
	// One severely throttled interval out of 600 leaves p95 at zero.
	if err := json.Unmarshal([]byte(`{"observedCpuThrottlingAvailable":true,"observedCpuThrottlingRatio":0.0015,"observedCpuThrottlingPeakRatio":0,"observedCpuThrottlingMaxRatio":0.9}`), &in); err != nil {
		t.Fatal(err)
	}
	rec := mustRecommend(t, in)
	if rec.CPURequestMilli < in.CPURequestsMilli || rec.CPULimitMilli < in.CPULimitMilli || rec.Assessment.CPUConstraint.Status != "constrained" {
		t.Fatalf("90%% throttling was lost in averages: %dm/%dm %+v", rec.CPURequestMilli, rec.CPULimitMilli, rec.Assessment.CPUConstraint)
	}
	if err := json.Unmarshal([]byte(`{"observedCpuThrottlingMaxRatio":1.1}`), &in); err != nil {
		t.Fatal(err)
	}
	if _, err := Recommend(in); err == nil {
		t.Fatal("invalid max accepted")
	}
}

func TestContradictoryReplicaCountsCannotAuthorizeReduction(t *testing.T) {
	in := steadyInput()
	in.Replicas = 2
	in.ReplicaCoverage = completeReplicaCoverage()
	in.ReplicaCoverage.CPUObservedReplicas = 1
	in.ReplicaCoverage.ObservedReplicas = 1
	in.ObservedCPUThrottlingAvailable = true
	in.ObservedOOMAvailable = true
	if r, err := Recommend(in); err == nil && (r.DataQuality.Sufficient || r.CPURequestMilli < in.CPURequestsMilli) {
		t.Fatal("only one of two replicas observed, yet the current request was reduced")
	}
	in.ReplicaCoverage.ActiveReplicas = 1
	if r, err := Recommend(in); err == nil && (r.DataQuality.Sufficient || r.CPURequestMilli < in.CPURequestsMilli) {
		t.Fatal("active count masked the missing desired replica")
	}
}

// The last 180 points are deliberately above the training-only reduction
// floors (800m, 820Mi), but below the unchanged requests (1000m, 1024Mi).
// Reusing even a single aggregate safety signal from the future can turn
// this failed validation into a false pass.
func TestHoldoutDoesNotTrainOnFutureEvidence(t *testing.T) {
	for _, resource := range []string{"cpu", "memory"} {
		t.Run(resource, func(t *testing.T) {
			in := steadyInput()
			for i := range in.CPUSamplesMilli {
				in.CPUSamplesMilli[i], in.MemorySamplesBytes[i] = 400, 400<<20
				if i >= 420 {
					if resource == "cpu" {
						in.CPUSamplesMilli[i] = 900
					} else {
						in.MemorySamplesBytes[i] = 950 << 20
					}
				}
			}
			baseline := outOfSample(in)
			if !baseline.Performed || baseline.TrainSamples != 420 || baseline.TestSamples != 180 || baseline.Passed {
				t.Fatalf("expected failed 420/180 holdout: %+v", baseline)
			}
			if resource == "cpu" && *baseline.CPUOverRequest != 1 || resource == "memory" && *baseline.MemoryOverRequest != 1 {
				t.Fatal("all 180 later observations must exceed the earlier request")
			}
			for name, mutate := range map[string]func(*Input){
				"throttling": func(i *Input) {
					i.ObservedCPUThrottlingAvailable = true
					i.ObservedCPUThrottlingRatio = .15
					i.ObservedCPUThrottlingPeakRatio = .6
				},
				"oom": func(i *Input) { i.ObservedOOMAvailable = true; i.ObservedOOMKills = 1; i.ObservedContainerRestarts = 1 },
				"pressure": func(i *Input) {
					i.ObservedCPUPressureAvailable = true
					i.ObservedCPUPressurePeakRatio = .3
					i.ObservedMemoryPressureAvailable = true
					i.ObservedMemoryPressurePeakRatio = .2
				},
				"forecast": func(i *Input) {
					coverage := .94
					i.Forecast = &ForecastContext{Horizon: 24 * time.Hour, CPUPeakMilli: 1000, CPUUpperMilli: 1200, MemoryPeakBytes: 1200 << 20, MemoryUpperBytes: 1600 << 20, IntervalLevel: .9, EmpiricalCoverage: &coverage}
				},
				"coverage": func(i *Input) {
					i.ReplicaCoverage = &ReplicaCoverage{ExpectedReplicas: i.Replicas, Complete: false}
					i.DataQualityIssues = []string{"missing final sample"}
				},
			} {
				t.Run(name, func(t *testing.T) {
					received := in
					mutate(&received)
					train, err := Recommend(trainingInput(received, 420))
					if err != nil || train.CPURequestMilli != 800 || train.MemoryRequestBytes != 820<<20 {
						t.Fatalf("unexpected training values %dm/%dMi err=%v", train.CPURequestMilli, train.MemoryRequestBytes>>20, err)
					}
					rec := mustRecommend(t, received)
					if got := rec.Assessment.OutOfSample; !reflect.DeepEqual(got, baseline) {
						t.Errorf("full-window %s altered validation: %s (expected %s)", name, got.Detail, baseline.Detail)
					}
					if name == "throttling" && rec.CPURequestMilli < in.CPURequestsMilli || name == "oom" && rec.MemoryRequestBytes < in.MemoryRequestsBytes {
						t.Fatal("current sizing discarded a safety event")
					}
					if name == "coverage" && rec.DataQuality.Sufficient {
						t.Fatal("full-window quality gate was lost")
					}
				})
			}
		})
	}
}

func TestHoldoutNeedsPairedObservations(t *testing.T) {
	in := steadyInput()
	in.MemorySamplesBytes = in.MemorySamplesBytes[1:]
	if got := outOfSample(in); got.Performed || got.Passed {
		t.Fatalf("unpaired time grids were presented as a holdout: %+v", got)
	}
}

func TestSignalsFromOneReplicaAreNotCompleteMeasurements(t *testing.T) {
	in := steadyInput()
	in.ReplicaCoverage = &ReplicaCoverage{ExpectedReplicas: in.Replicas, Complete: false}
	in.ObservedCPUThrottlingRatio = .07
	in.ObservedCPUPressureRatio = .07
	in.ObservedMemoryPressurePeakRatio = .09
	in.ObservedOOMKills = 1
	r := mustRecommend(t, in)
	c := r.Assessment.CPUConstraint
	if r.CPUThrottlingAvailable || r.CPUPressureAvailable || r.MemoryPressureAvailable || c.ThrottlingAvailable || c.PressureAvailable || r.Assessment.MemoryRisk.MemoryPressureAvailable || r.Assessment.MemoryRisk.OOMHistoryAvailable {
		t.Error("incomplete measurements promoted to complete telemetry")
	}
	if c.Status != "constrained" || len(c.Signals) != 2 || r.Assessment.MemoryRisk.OOMKills != 1 || r.CPURequestMilli < in.CPURequestsMilli || r.MemoryRequestBytes < in.MemoryRequestsBytes {
		t.Fatalf("known harm must remain visible even on partial coverage: %+v", c)
	}
}

func TestSafeBoundsSurvivePolicyClamping(t *testing.T) {
	in := steadyInput()
	p := DefaultPolicy()
	p.MaximumCPUMilli = 1200
	p.MaximumMemoryBytes = 1100 << 20
	in.Policy = &p
	in.ObservedOOMKills = 1
	in.ObservedCPUThrottlingRatio = .1
	in.DataQualityIssues = []string{"partial observation"}
	r := mustRecommend(t, in)
	if r.MemoryLimitBytes < in.MemoryLimitBytes || r.CPULimitMilli < in.CPULimitMilli || r.Assessment.Status != StatusInsufficientData {
		t.Fatalf("policy clamp overrode non-reduction gate: %dm, %dMi", r.CPULimitMilli, r.MemoryLimitBytes>>20)
	}
	in.DataQualityIssues = nil
	in.ObservedOOMKills = 0
	in.ObservedCPUThrottlingRatio = 0
	r = mustRecommend(t, in)
	if r.Assessment.Status != StatusHold {
		t.Fatalf("a change conflicting with the policy ceiling was offered: %s", r.Assessment.Status)
	}
}

func TestRepeatedShortSpikesDoNotHideBehindP99(t *testing.T) {
	in := baseInput()
	in.SampleIntervalSeconds = 300
	in.CPUSamplesMilli = fiveMinute(4*perDay, 100, 980, 1, 50, perDay+50, 2*perDay+50, 3*perDay+50)
	in.MemorySamplesBytes = samples(4*perDay, 180<<20)
	r := mustRecommend(t, in)
	if r.Spikes.Classification != SpikesRecurring || r.CPU.P99 >= 980 || r.CPURequestMilli < in.CPURequestsMilli || r.CPULimitMilli < in.CPULimitMilli {
		t.Fatalf("recurring spikes hidden below P99: %+v CPU=%dm/%dm", r.Spikes, r.CPURequestMilli, r.CPULimitMilli)
	}
}

func TestMemoryRiskDoesNotExtrapolateASettledPlateau(t *testing.T) {
	for name, trace := range map[string]func(int) float64{
		"warmup": func(i int) float64 { return float64(200 + min(i, 80)*4) },
		"step": func(i int) float64 {
			if i >= 84 {
				return 540
			}
			return 200
		},
		"gc": func(i int) float64 { return float64(200 + (i%8)*20) },
		"temporary": func(i int) float64 {
			if i == 98 {
				return 600
			}
			return 200
		},
		"reclamation": func(i int) float64 { return float64(600 - min(i, 80)*4) },
	} {
		t.Run(name, func(t *testing.T) {
			in := baseInput()
			in.SampleIntervalSeconds = 3600
			in.CPUSamplesMilli = samples(168, 100)
			in.MemorySamplesBytes = make([]float64, 168)
			for i := range in.MemorySamplesBytes {
				in.MemorySamplesBytes[i] = trace(i) * (1 << 20)
			}
			r := mustRecommend(t, in)
			risk := r.Assessment.MemoryRisk
			if risk.GrowthClassification == "suspicious_growth" || risk.TimeToLimitSeconds != nil || strings.Contains(strings.Join(r.Warnings, " "), "possible leak") {
				t.Fatalf("stable or reclaimed memory classified as continuing growth: %s / %s", risk.GrowthClassification, risk.LimitStatus)
			}
		})
	}
}

func TestNearLimitUsesExactInclusiveFraction(t *testing.T) {
	got := nearLimit([]float64{94.2, 95, 95.94, 95.95, 96}, 101)
	if got == nil {
		t.Fatal("missing measured fraction")
	}
	if *got != .4 {
		t.Fatalf("95%% of 101m is 95.95m, got near-limit share %v", *got)
	}
}

func TestResourceQuantityRejectsNonfiniteAndUnbounded(t *testing.T) {
	for _, s := range []string{"NaN", "NaNm", "1000000001m", "1e80m"} {
		if _, err := ParseCPUQuantity(s); err == nil {
			t.Errorf("invalid CPU %q accepted", s)
		}
	}
	for _, s := range []string{"NaN", "NaNMi"} {
		if _, err := ParseMemoryQuantity(s); err == nil {
			t.Errorf("invalid memory %q accepted", s)
		}
	}
}

func TestIndependentReferenceForBalancedSizing(t *testing.T) {
	// An ordered arithmetic sequence yields the exact interpolated quantile
	// first + q*(n-1)*increment without calling the production percentile code.
	in := steadyInput()
	in.CPURequestsMilli, in.CPULimitMilli = 500, 1000
	in.MemoryRequestsBytes, in.MemoryLimitBytes = 300<<20, 600<<20
	in.SampleIntervalSeconds = 15
	for i := range in.CPUSamplesMilli {
		in.CPUSamplesMilli[i] = 400 + float64(i)/10
		in.MemorySamplesBytes[i] = (300 + float64(i)/10) * (1 << 20)
	}
	r := mustRecommend(t, in)
	for _, tc := range []struct{ q, cpu, mem float64 }{{.5, r.CPU.P50, r.Memory.P50}, {.9, r.CPU.P90, r.Memory.P90}, {.95, r.CPU.P95, r.Memory.P95}, {.99, r.CPU.P99, r.Memory.P99}, {1, r.CPU.Max, r.Memory.Max}} {
		if math.Abs(tc.cpu-(400+59.9*tc.q)) > 1e-9 || math.Abs(tc.mem/(1<<20)-(300+59.9*tc.q)) > 1e-9 {
			t.Fatalf("percentile %v got cpu %v memory %v", tc.q, tc.cpu, tc.mem)
		}
	}
	// CPU: ceil(456.905*1.30)=594m, limit floor of 800m.
	// Memory: ceil(359.301*1.25)=450Mi, ceil(359.301*1.50)=539Mi.
	if r.CPURequestMilli != 594 || r.CPULimitMilli != 800 || r.MemoryRequestBytes != 450<<20 || r.MemoryLimitBytes != 539<<20 || r.ConfidenceScore != .84 {
		t.Fatalf("independent reference mismatch: got %dm/%dm %dMi/%dMi confidence %.2f", r.CPURequestMilli, r.CPULimitMilli, r.MemoryRequestBytes>>20, r.MemoryLimitBytes>>20, r.ConfidenceScore)
	}
}

func TestUnmeasuredOOMAllocationBlocksApproval(t *testing.T) {
	in := steadyInput()
	in.ObservedOOMAvailable = true
	in.ObservedOOMKills = 1
	in.ObservedContainerRestarts = 1
	r := mustRecommend(t, in)
	if r.Assessment.Status != StatusHold || !strings.Contains(strings.Join(r.Assessment.StatusReasons, " "), "failed allocation") || r.MemoryLimitBytes < in.MemoryLimitBytes || r.Risk != "high" {
		t.Fatalf("censored demand must not be actionable: %s %v", r.Assessment.Status, r.Assessment.StatusReasons)
	}
	in.DataQualityIssues = []string{"partial history"}
	if r := mustRecommend(t, in); r.Assessment.Status != StatusInsufficientData {
		t.Fatal(r.Assessment.Status)
	}
}

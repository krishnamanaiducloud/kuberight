package benchmark

import "testing"

func TestForecastBenchmarkNeverScoresImputedHistory(t *testing.T) {
	series := cyclicTrace("missing-final-hour", 0, -1)
	for i := len(series.CPUMilli) - 24; i < len(series.CPUMilli)-12; i++ {
		series.CPUMilli[i] = nil
	}
	config := DefaultForecastTraceConfig()
	config.BootstrapSamples = 100
	summary := RunForecastTraces([]TraceSeries{series}, config).Summaries
	if summary[0].Workloads != 0 || summary[0].Skipped != 1 || summary[1].Workloads != 1 {
		t.Fatalf("missing target was scored or complete resource was discarded: %+v", summary)
	}
}

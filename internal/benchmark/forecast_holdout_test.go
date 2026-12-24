package benchmark

import (
	"testing"

	"github.com/kuberight/kuberight/internal/forecast"
)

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

func TestForecastBenchmarkRejectsPartialHours(t *testing.T) {
	config := DefaultForecastTraceConfig()
	config.BootstrapSamples = 30
	series := cyclicTrace("partial-score", 0, -1)
	// A missing five-minute peak cannot be represented by the other 11 slots.
	series.CPUMilli[len(series.CPUMilli)-49] = nil
	summary := RunForecastTraces([]TraceSeries{series}, config).Summaries
	if summary[0].Workloads != 0 || summary[0].Skipped != 1 || summary[1].Workloads != 1 {
		t.Fatalf("partial target scored or complete resource discarded: %+v", summary)
	}
	if _, _, ok := hourly(make([]float64, 3600/stepSeconds+1)); ok {
		t.Fatal("last incomplete hour was silently discarded")
	}
}

func TestForecastBenchmarkDistinguishesIdleFromPerfect(t *testing.T) {
	config := DefaultForecastTraceConfig()
	config.BootstrapSamples = 20
	series := cyclicTrace("perfect", 0, -1)
	positive, zero := 100.0, 0.0
	for i := range series.CPUMilli {
		series.CPUMilli[i] = &positive
		series.MemoryBytes[i] = &zero
	}
	summary := RunForecastTraces([]TraceSeries{series}, config).Summaries
	perfect, idle := summary[0], summary[1]
	if perfect.Workloads != 1 || perfect.WAPECases != 1 || perfect.UndefinedWAPECases != 0 || perfect.MedianWAPE == nil || *perfect.MedianWAPE != 0 || perfect.MedianBaselineWAPE == nil || *perfect.MedianBaselineWAPE != 0 || perfect.MeanCaseWAPE == nil || *perfect.MeanCaseWAPE != 0 || perfect.PooledWAPE == nil || *perfect.PooledWAPE != 0 {
		t.Fatalf("perfect case lost: %+v", perfect)
	}
	if idle.Workloads != 1 || idle.WAPECases != 0 || idle.UndefinedWAPECases != 1 || idle.MedianWAPE != nil || idle.MedianBaselineWAPE != nil || idle.MeanCaseWAPE != nil || idle.PooledWAPE != nil {
		t.Fatalf("idle cases treated as measured zero WAPE: %+v", idle)
	}
}

func TestForecastBenchmarkPoolsNumeratorsIncludingZeroDemandErrors(t *testing.T) {
	config := DefaultForecastTraceConfig()
	config.BootstrapSamples = 20
	outcomes := []forecastOutcome{
		{ok: true, totals: forecast.ErrorTotals{Demand: 1, AbsoluteError: 1, BaselineAbsoluteError: 1}},
		{ok: true, totals: forecast.ErrorTotals{Demand: 99, AbsoluteError: 0, BaselineAbsoluteError: 99}},
		{ok: true, totals: forecast.ErrorTotals{Demand: 0, AbsoluteError: 1, BaselineAbsoluteError: 0}},
		{},
	}
	summary := summarizeForecasts("cpu", outcomes, config)
	if summary.Workloads != 3 || summary.Skipped != 1 || summary.WAPECases != 2 || summary.UndefinedWAPECases != 1 || summary.MeanCaseWAPE == nil || *summary.MeanCaseWAPE != .5 || summary.PooledWAPE == nil || *summary.PooledWAPE != .02 || summary.MedianBaselineWAPE == nil || *summary.MedianBaselineWAPE != 1 {
		t.Fatalf("mean and pooled WAPE must have different weights: %+v", summary)
	}
}

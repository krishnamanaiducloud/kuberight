package optimizer

import "testing"

func BenchmarkAssessMemoryRisk(b *testing.B) {
	const intervalSeconds = int64(5 * 60)
	const sampleCount = 7 * 24 * 12
	input := Input{
		SampleIntervalSeconds:           intervalSeconds,
		MemoryLimitBytes:                2 * 1024 * 1024 * 1024,
		MemorySamplesBytes:              make([]float64, sampleCount),
		ObservedMemoryPressureAvailable: true,
	}
	for index := range input.MemorySamplesBytes {
		input.MemorySamplesBytes[index] = float64(700*1024*1024) + float64(index)*float64(1024*1024)/float64(12)
	}
	trend := TrendSummary{SlopePerDay: 2 * 1024 * 1024, GrowthPerDayPercent: 0.3, RSquared: 0.99, Significant: true}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = assessMemoryRisk(input, trend, true)
	}
}

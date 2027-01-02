package forecast

// fitMemoryTrend offers an undamped alternative to Holt on sustained
// growth. Use Theil-Sen slopes over a bounded recent prefix so a lone spike
// cannot dictate the trend. It must beat persistence on measured targets.
func fitMemoryTrend(train []float64) predictor {
	x := train[max(0, len(train)-96):]
	slopes := make([]float64, 0, len(x)*(len(x)-1)/2)
	for j, y := range x {
		for i, earlier := range x[:j] {
			slopes = append(slopes, (y-earlier)/float64(j-i))
		}
	}
	slope := median(slopes)
	levels := make([]float64, len(x))
	for i, y := range x {
		levels[i] = y + slope*float64(len(x)-1-i)
	}
	last := median(levels)
	return func(h int) []float64 {
		result := make([]float64, h)
		for i := range result {
			result[i] = last + slope*float64(i+1)
		}
		return result
	}
}

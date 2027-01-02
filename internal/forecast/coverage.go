package forecast

import (
	"fmt"
	"math"
	"time"
)

func measuredCount(values []float64) int {
	count := 0
	for _, y := range values {
		if !math.IsNaN(y) {
			count++
		}
	}
	return count
}

// Gaps may supply positions in a training grid, never additional evidence.
func checkCoverage(values []float64) error {
	n := measuredCount(values)
	if n < minimumHistory || n*5 < 4*len(values) {
		return fmt.Errorf("%w: %d of %d retained slots measured. Require at least %d measured points and 80%% coverage after the last gap longer than %d slots", ErrInsufficientHistory, n, len(values), minimumHistory, interpolateSteps)
	}
	return nil
}

// Mirror prepare's rounding to the nearest slot anchored at the first
// timestamp. Multiple readings in one slot represent one measured peak.
func irregularity(timestamps []time.Time, interval time.Duration) (offGrid, merged int) {
	previous := -1
	for _, t := range timestamps {
		offset := t.Sub(timestamps[0])
		if offset%interval != 0 {
			offGrid++
		}
		slot := int(math.Round(float64(offset) / float64(interval)))
		if slot == previous {
			merged++
		}
		previous = slot
	}
	return
}

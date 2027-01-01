package httpapi

import (
	"time"

	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/stats"
	"github.com/kuberight/kuberight/internal/usage"
)

// Only score contiguous history. Compressing gaps creates fictional cycles.
func outlook(series usage.Series, step time.Duration, spec *WorkloadSpec, req forecastRequestBody) map[string]any {
	out := map[string]any{}
	if spec != nil && (req.Scope == "" || req.Scope == "container") {
		if c, ok := spec.Container(req.Container); ok {
			out["current"] = c
		}
	}
	if len(series.Points) < 2 || step <= 0 {
		return out
	}
	for i := 1; i < len(series.Points); i++ {
		if series.Points[i].Timestamp.Sub(series.Points[i-1].Timestamp) != step {
			return out
		}
	}
	values := series.Values()
	out["trend"] = optimizer.Trend(values, int64(step/time.Second))
	periods := []int{}
	for _, d := range []time.Duration{24 * time.Hour, 7 * 24 * time.Hour} {
		if d/step >= 2 && len(values) >= int(3*(d/step)) {
			periods = append(periods, int(d/step))
		}
	}
	if len(periods) > 0 {
		out["seasonality"] = stats.DetectSeasonality(values, periods, 0.5)
	}
	return out
}

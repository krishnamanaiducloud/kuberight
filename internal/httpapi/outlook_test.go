package httpapi

import (
	"github.com/kuberight/kuberight/internal/stats"
	"testing"
	"time"
)

func TestOutlookNoScopeLeakOrGapCompression(t *testing.T) {
	s := *linearSeries("cpu", fixedNow, time.Hour, 240, func(i int) float64 { return float64(50 + i%24) })
	spec := checkoutSpec()
	req := forecastRequestBody{Container: "api"}
	out := outlook(s, time.Hour, &spec, req)
	if out["current"] == nil || !out["seasonality"].(stats.Seasonality).Detected {
		t.Fatal(out)
	}
	req.Scope = "namespace"
	s.Points = append(s.Points[:7], s.Points[8:]...)
	if len(outlook(s, time.Hour, &spec, req)) != 0 {
		t.Fatal("cannot compare namespace total with one container or drop missing intervals")
	}
}

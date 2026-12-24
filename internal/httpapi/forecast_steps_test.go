package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/kuberight/kuberight/internal/config"
)

func TestForecastQuarterHourSteps(t *testing.T) {
	source := healthyUsage(120)
	forecaster := &fakeForecaster{}
	api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: forecaster})
	response, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", `{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","horizon":2,"step":"15m"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	window := source.windows[len(source.windows)-1]
	if forecaster.request.IntervalSeconds != 900 || forecaster.request.Horizon != 2 || window.Step != 15*time.Minute || body["step"] != "15m0s" {
		t.Errorf("request=%+v window=%+v step=%v", forecaster.request, window, body["step"])
	}
	points := body["forecast"].([]any)
	last := source.history.CPU.Points[len(source.history.CPU.Points)-1].Timestamp
	if len(points) != 2 || points[1].(map[string]any)["timestamp"] != last.Add(30*time.Minute).Format(time.RFC3339) {
		t.Fatalf("forecast steps=%v", points)
	}
}

func TestExplicitHourlyStepOverridesCustomDefault(t *testing.T) {
	source := healthyUsage(120)
	forecaster := &fakeForecaster{}
	api := newTestAPI(t, func(c *config.Config) { c.ForecastStep = 15 * time.Minute }, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: forecaster})
	for _, sample := range []struct {
		body    string
		seconds int
	}{
		{`{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","horizon":1,"step":"1h"}`, 3600},
		{`{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","horizon":1}`, 900},
	} {
		response, _ := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", sample.body)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if forecaster.request.IntervalSeconds != sample.seconds {
			t.Fatalf("request %s sent %d seconds, want %d", sample.body, forecaster.request.IntervalSeconds, sample.seconds)
		}
	}
}

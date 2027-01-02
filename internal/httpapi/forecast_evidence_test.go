package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/kuberight/kuberight/internal/forecast"
	"github.com/kuberight/kuberight/internal/usage"
)

func TestForecastFiveMinuteBudget(t *testing.T) {
	for _, c := range []struct {
		horizon int
		status  int
	}{{72, 200}, {144, 200}, {288, 200}, {289, 400}, {2161, 400}} {
		t.Run(fmt.Sprint(c.horizon), func(t *testing.T) {
			source := healthyUsage(900)
			// A current grid must include the most recently completed bucket.
			for i := range source.history.CPU.Points {
				source.history.CPU.Points[i].Timestamp = fixedNow.Truncate(5 * time.Minute).Add(time.Duration(i-899) * 5 * time.Minute)
			}
			forecaster := &fakeForecaster{}
			api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: forecaster})
			payload := fmt.Sprintf(`{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","horizon":%d,"step":"5m"}`, c.horizon)
			res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", payload)
			if res.Code != c.status {
				t.Fatalf("%d %v", res.Code, body["error"])
			}
			if c.status != 200 {
				return
			}
			w := source.windows[0]
			if w.Step != 5*time.Minute || !w.End.Equal(w.End.Truncate(w.Step)) || forecaster.request.IntervalSeconds != 300 || len(body["forecast"].([]any)) != c.horizon {
				t.Fatal("wrong resolution, end or horizon")
			}
			ev := body["evidence"].(map[string]any)
			if ev["observedPoints"] != float64(900) || ev["expectedPoints"] != float64(4033) {
				t.Fatal(ev)
			}
			if c.horizon == 288 && (ev["minimumSelectionSamples"] != 864.0 || ev["minimumCalibrationSamples"] != 2304.0) {
				t.Fatal(ev)
			}
		})
	}
}

func TestForecastAttributionCannotSilentlyDowngrade(t *testing.T) {
	spec := checkoutSpec()
	spec.MetricIdentity = recommendationIdentity(2)
	for _, c := range []struct {
		name      string
		inventory fakeInventory
		status    int
	}{
		{"deleted", fakeInventory{err: ErrWorkloadNotFound}, 404},
		{"scope", fakeInventory{err: ErrWorkloadOutOfScope}, 422},
		{"no UID source", fakeInventory{spec: spec}, 422},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := healthyUsage(100)
			api := newTestAPI(t, nil, Dependencies{Provider: c.inventory, Usage: src, Forecaster: &fakeForecaster{}})
			res, _ := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", `{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","horizon":3}`)
			if res.Code != c.status || len(src.windows) != 0 {
				t.Fatalf("got %d, unrestricted history queries %d", res.Code, len(src.windows))
			}
		})
	}
}

func TestForecastBudgetExcludesGapsAndStaleTails(t *testing.T) {
	end := time.Unix(3600000, 0).UTC()
	step := 5 * time.Minute
	w := usage.Window{Duration: 2 * time.Hour, Step: step, End: end}
	var pts []usage.Point
	for i := -24; i <= 0; i++ {
		if i != -6 {
			pts = append(pts, usage.Point{Timestamp: end.Add(time.Duration(i) * step)})
		}
	}
	e, err := forecastEvidenceFor(w, pts, 3, .9)
	if err != nil || e.ContiguousPoints != 6 || e.MissingSlots != 1 || e.ExpectedPoints != 25 || e.SelectionFolds != 0 || e.FirstSelectionScore != nil {
		t.Fatalf("%+v %v", e, err)
	}
	w.Duration = 48 * time.Hour
	e, err = forecastEvidenceFor(w, pts, 3, .9)
	if err != nil || e.FirstSelectionScore == nil || !e.FirstSelectionScore.Equal(end.Add(45*step)) {
		t.Fatalf("%+v %v", e, err)
	}
	e, err = forecastEvidenceFor(w, pts[:len(pts)-1], 3, .9)
	if err != nil || e.ContiguousPoints != 0 {
		t.Fatalf("stale tail counted as current: %+v %v", e, err)
	}
}

func TestForecastInsufficientHistoryStillReportsBudget(t *testing.T) {
	source := healthyUsage(12)
	api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: &fakeForecaster{}})
	res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", `{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","step":"5m","horizon":288}`)
	if res.Code != 422 || body["error"].(map[string]any)["code"] != "insufficient_history" {
		t.Fatalf("status %d %v", res.Code, body["error"])
	}
	ev := body["evidence"].(map[string]any)
	if ev["observedPoints"] != 12.0 || ev["minimumSelectionSamples"] != 864.0 || ev["bucketWarmupSeconds"] != 300.0 || ev["firstCalibratedScore"] == nil {
		t.Fatal(ev)
	}
}

func TestForecastNewUIDBeforeFirstDailyBucket(t *testing.T) {
	end := fixedNow.Truncate(24 * time.Hour)
	for _, tc := range []struct {
		resource string
		horizon  int
		created  time.Time
	}{
		{"cpu", 30, fixedNow.Add(-time.Hour)},
		{"memory", 90, end},
	} {
		t.Run(tc.resource, func(t *testing.T) {
			spec := checkoutSpec()
			spec.MetricIdentity = &usage.WorkloadIdentity{UID: "uid-new", CreatedAt: tc.created, ExpectedReplicas: 1}
			forecaster := &fakeForecaster{}
			// Use the real planner. No Prometheus query can be made for this UID yet.
			api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: spec}, Usage: usage.NewSource(nil), Forecaster: forecaster})
			payload := fmt.Sprintf(`{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"%s","step":"24h","horizon":%d}`, tc.resource, tc.horizon)
			res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", payload)
			if res.Code != http.StatusUnprocessableEntity || body["error"].(map[string]any)["code"] != "insufficient_history" || forecaster.request.Horizon != 0 {
				t.Fatalf("status=%d body=%v forecast=%+v", res.Code, body, forecaster.request)
			}
			ev, ok := body["evidence"].(map[string]any)
			if !ok || ev["horizonSteps"] != float64(tc.horizon) || ev["stepSeconds"] != 86400.0 || ev["windowEnd"] != end.Format(time.RFC3339) ||
				ev["expectedPoints"] != float64(2*tc.horizon+1) || ev["missingSlots"] != ev["expectedPoints"] || ev["observedPoints"] != 0.0 || ev["contiguousPoints"] != 0.0 {
				t.Fatalf("expected an empty daily history budget, got %v", ev)
			}
		})
	}
}

func TestForecastNewUIDPreservesAttributionFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		identity usage.WorkloadIdentity
	}{
		{"missing UID", usage.WorkloadIdentity{CreatedAt: fixedNow}},
		{"unresolved ownership", usage.WorkloadIdentity{UID: "uid-new", CreatedAt: fixedNow, ResolutionIssues: []string{"unknown owner"}}},
		{"future creation", usage.WorkloadIdentity{UID: "uid-new", CreatedAt: fixedNow.Add(time.Second)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := checkoutSpec()
			spec.MetricIdentity = &tc.identity
			forecaster := &fakeForecaster{}
			api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: spec}, Usage: usage.NewSource(nil), Forecaster: forecaster})
			res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", `{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","step":"24h","horizon":30}`)
			if res.Code != http.StatusUnprocessableEntity || body["error"].(map[string]any)["code"] != "metric_attribution_incomplete" || body["evidence"] != nil || forecaster.request.Horizon != 0 {
				t.Fatalf("status=%d body=%v forecast=%+v", res.Code, body, forecaster.request)
			}
		})
	}
}

func TestForecastBudgetAfterLongGap(t *testing.T) {
	for _, tail := range []int{21, 55, 72} {
		t.Run(fmt.Sprint(tail), func(t *testing.T) {
			source := healthyUsage(120)
			pts := source.history.CPU.Points
			for i := range pts {
				pts[i].Timestamp = fixedNow.Truncate(5 * time.Minute).Add(time.Duration(i-len(pts)+1) * 5 * time.Minute)
			}
			source.history.CPU.Points = append(pts[:len(pts)-tail-6], pts[len(pts)-tail:]...)
			api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: forecast.NewEngine(1)})
			res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", `{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"cpu","step":"5m","horizon":72}`)
			if tail == 72 {
				if res.Code != http.StatusOK || len(body["forecast"].([]any)) != 72 {
					t.Fatalf("enough usable history: %d %v", res.Code, body)
				}
			} else if res.Code != http.StatusUnprocessableEntity || body["forecast"] != nil || body["error"].(map[string]any)["code"] != "insufficient_history" {
				t.Fatalf("short segment: %d %v", res.Code, body)
			}
			ev := body["evidence"].(map[string]any)
			if ev["contiguousPoints"] != float64(tail) || ev["observedPoints"] != 114.0 || ev["horizonSteps"] != 72.0 || ev["firstSelectionScore"] == nil {
				t.Fatal(ev)
			}
		})
	}
}

func TestMinuteForecastRejectsStaleAndReportsPartialHistory(t *testing.T) {
	for _, h := range []int{3, 10, 30, 60} {
		source := healthyUsage(300)
		original := source.history.Memory.Points
		source.history.Memory.Points = nil
		for i, p := range original {
			if i%11 == 5 {
				continue
			}
			p.Timestamp = fixedNow.Truncate(time.Minute).Add(time.Duration(i-299) * time.Minute)
			p.Value = float64(40+i) * (1 << 20)
			source.history.Memory.Points = append(source.history.Memory.Points, p)
		}
		api := newTestAPI(t, nil, Dependencies{Provider: fakeInventory{spec: checkoutSpec()}, Usage: source, Forecaster: forecast.NewEngine(1)})
		payload := fmt.Sprintf(`{"namespace":"shop","kind":"Deployment","workload":"checkout","container":"api","resource":"memory","horizon":%d,"step":"1m"}`, h)
		res, body := api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", payload)
		if res.Code != 200 || body["step"] != "1m0s" || len(body["forecast"].([]any)) != h {
			t.Fatalf("h=%d status %d %v", h, res.Code, body["error"])
		}
		diag := body["diagnostics"].(map[string]any)
		if diag["confidence"].(float64) > .3 || diag["dataQuality"].(map[string]any)["interpolated"].(float64) == 0 {
			t.Fatal(diag)
		}
		source.history.Memory.Points = source.history.Memory.Points[:len(source.history.Memory.Points)-1]
		res, body = api.do(t, http.MethodPost, "/api/v1/forecasts", "alice", payload)
		if res.Code != 422 || body["forecast"] != nil || body["error"].(map[string]any)["code"] != "insufficient_history" {
			t.Fatal("stale data presented as current")
		}
	}
}

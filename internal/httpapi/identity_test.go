package httpapi

import (
	"github.com/kuberight/kuberight/internal/pricing"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoleBoundaries(t *testing.T) {
	for _, v := range []struct {
		path       string
		op, viewer bool
	}{{"/api/v1/recommendations/r/review", true, false}, {"/api/v1/policies", false, false}, {"/api/v1/fleet/schedules", false, false}, {"/api/v1/forecasts", true, true}, {"/api/v1/recommendations/r/pull-request", false, false}} {
		if allowed("viewer", "POST", v.path) != v.viewer || allowed("operator", "POST", v.path) != v.op || !allowed("admin", "POST", v.path) {
			t.Fatal(v.path)
		}
	}
	var id *Identity
	h := id.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), false)
	for m, c := range map[string]int{"GET": 204, "POST": 403, "DELETE": 403} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(m, "/api/v1/policies", nil))
		if w.Code != c {
			t.Error(m, w.Code)
		}
	}
}
func TestOIDCGroupPrecedence(t *testing.T) {
	i := Identity{Groups: map[string]string{"ops": "operator", "read": "viewer", "owners": "admin"}}
	for expected, claims := range map[string][]string{"": {"other"}, "admin": {"ops", "owners", "read"}, "operator": {"read", "ops"}, "viewer": {"read"}} {
		if i.mapGroups(claims) != expected {
			t.Error(expected)
		}
	}
}
func TestConfiguredUnitHours(t *testing.T) {
	s := apiServer{}
	p := pricing.Prices{CPUCoreHour: 0.045, MemoryGiBHour: 0.006, Source: pricing.SourceConfigured}
	for h, want := range map[int]float64{0: 37.23, 720: 36.72, 744: 37.944, 1: 0.051} {
		s.config.CostHours = h
		v, _, ok := s.allocationCost(p, 500, 1<<29, 2)
		if !ok || math.Abs(v-want) > 1e-8 {
			t.Errorf("%d hours: %v", h, v)
		}
	}
}

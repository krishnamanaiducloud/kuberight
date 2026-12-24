package httpapi

import (
	"context"
	"github.com/kuberight/kuberight/internal/config"
	"github.com/kuberight/kuberight/internal/pricing"
	"math"
	"net/http"
	"strings"
	"testing"
)

func TestCapacityOpenCostMissingOrIncompleteIsUnpriced(t *testing.T) {
	for _, rates := range []pricing.Static{{}, {CPUCoreHour: .04}, {MemoryGiBHour: .005}} {
		server := &apiServer{config: config.Config{OpenCostURL: "https://opencost.lab.invalid"}, pricer: rates}
		cost := server.costTiers(context.Background(), packingResult{CPURequested: 1000, MemoryRequests: 1 << 30}, packingResult{}, nil)
		if cost["available"] != false || cost["requestReduction"] != nil || cost["feasibleNodeSavings"] != nil || cost["reason"] == nil {
			t.Errorf("incomplete rates %+v produced invented prices %+v", rates, cost)
		}
	}
}
func TestCapacityOpenCostNoPriceHTTP(t *testing.T) {
	api := capacityCostAPI(t, func(cfg *config.Config) { cfg.OpenCostURL = "https://opencost.lab.invalid" })
	resp, body := api.do(t, http.MethodGet, "/api/v1/capacity", "alice", "")
	if resp.Code != 200 {
		t.Fatalf("status %d", resp.Code)
	}
	cost := body["costTiers"].(map[string]any)
	if cost["available"] != false || cost["requestReduction"] != nil || cost["feasibleNodeSavings"] != nil || cost["reason"] == nil {
		t.Errorf("incomplete rates returned prices: %+v", cost)
	}
}
func TestRequestMonthlyCostIndependentReference(t *testing.T) {
	for _, num := range []int32{1, 3, 97} {
		s := &apiServer{pricer: pricing.Static{CPUCoreHour: .04, MemoryGiBHour: .005}}
		cost, _, ok := s.monthlyCost(context.Background(), "orders", 250, 512*1024*1024, num)
		if !ok || math.Abs(cost-9.125*float64(num)) > 1e-8 {
			t.Fatal(num, cost, ok)
		}
	}
}

func TestMetricsNeverAssumeOneReplica(t *testing.T) {
	api := capacityCostAPI(t, func(c *config.Config) {
		c.ExportRecommendationMetrics = true
		c.CostCPUCoreHour = .04
		c.CostMemoryGiBHour = .005
	})
	resp, _ := api.do(t, http.MethodGet, "/metrics", "", "")
	if strings.Contains(resp.Body.String(), "kuberight_recommendation_monthly_savings{") {
		t.Fatal("zero recorded replicas exported as one")
	}
}

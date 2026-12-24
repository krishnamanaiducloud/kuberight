package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/kuberight/kuberight/internal/config"
	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/repository"
)

func TestAuditFilterBeforePagination(t *testing.T) {
	api := newTestAPI(t, nil, Dependencies{})
	for i, actor := range []string{"alice", "bob", "alice"} {
		if err := api.store.AppendAuditEvent(t.Context(), repository.AuditEvent{
			Timestamp: fixedNow.Add(time.Duration(i) * time.Minute), Actor: actor, Action: "gitops.pull_request",
			Resource: "recommendations/api", Outcome: "success", RequestID: []string{"first", "other", "last"}[i],
		}); err != nil {
			t.Fatal(err)
		}
	}
	response, body := api.do(t, http.MethodGet, "/api/v1/audit?filter=ALIce&page=2&pageSize=1", "alice", "")
	if response.Code != http.StatusOK || body["pagination"].(map[string]any)["total"] != float64(2) {
		t.Fatalf("unexpected filtered audit page: %s", response.Body)
	}
	items := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["requestId"] != "first" {
		t.Fatalf("expected oldest matching event, got %v", items)
	}
}

func TestSavingsFilterIncludesMatchingSummaryOnly(t *testing.T) {
	api := newTestAPI(t, func(cfg *config.Config) {
		cfg.CostCPUCoreHour, cfg.CostMemoryGiBHour, cfg.CostCurrency = 0.04, 0.005, "EUR"
	}, Dependencies{})
	for _, workload := range []string{"checkout", "worker"} {
		_, _, err := api.store.CreateRecommendation(t.Context(), optimizer.Recommendation{
			Namespace: "shop", Kind: "Deployment", Workload: workload, Container: "app", Replicas: 1,
			CurrentCPURequestMilli: 1000, CPURequestMilli: 500, CurrentMemoryRequestBytes: 1 << 30, MemoryRequestBytes: 1 << 30,
		}, repository.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	response, body := api.do(t, http.MethodGet, "/api/v1/savings?namespace=shop&filter=CHECK", "alice", "")
	if response.Code != http.StatusOK || body["pagination"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("unexpected filtered savings page: %s", response.Body)
	}
	items, summary := body["items"].([]any), body["summary"].(map[string]any)
	if len(items) != 1 || items[0].(map[string]any)["workload"] != "checkout" ||
		summary["recommendations"] != float64(1) || summary["theoreticalMonthlyChange"] != 14.6 {
		t.Fatalf("expected one matching workload and its monthly change, got %v", body)
	}
}

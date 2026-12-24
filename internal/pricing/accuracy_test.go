package pricing

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClusterPricesDoNotIncludeUnpairedHoursOrCost(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":[{"ok":{"cpuCoreHours":2,"cpuCost":0.10,"ramByteHours":1073741824,"ramCost":0.006},"unknown":{"cpuCoreHours":10,"ramByteHours":10737418240},"unpaired":{"cpuCost":1,"ramCost":0.10}}]}`))
	}))
	defer s.Close()
	oc, err := NewOpenCost(OpenCostOptions{Endpoint: s.URL, AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	p := oc.Prices(context.Background(), "other")
	if p.Source != SourceOpenCostCluster || math.Abs(p.CPUCoreHour-.05) > 1e-10 || math.Abs(p.MemoryGiBHour-.006) > 1e-10 {
		t.Errorf("incomplete prices biased cluster rate: %+v", p)
	}
}

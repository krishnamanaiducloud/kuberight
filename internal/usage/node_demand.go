package usage

import (
	"context"
	"time"

	"github.com/kuberight/kuberight/internal/metrics"
)

// NodeDemand reports observed container usage only. Exclude virtual pod
// cgroups and deduplicate identical container series from multiple scrapers.
func (s *Source) NodeDemand(ctx context.Context) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	end := s.now().UTC().Truncate(time.Minute)
	const selector = `{node!="",namespace!="",container!="",container!="POD"}`
	for key, expr := range map[string]string{"cpu": "rate(container_cpu_usage_seconds_total" + selector + "[5m])*1000", "memory": "container_memory_working_set_bytes" + selector} {
		result, err := s.client.QueryRange(ctx, metrics.RangeQuery{Name: "inventory.node." + key, Expression: "sum by(node)(max by(node,namespace,pod,container)(" + expr + "))", Start: end.Add(-time.Minute), End: end, Step: time.Minute})
		if err != nil {
			continue
		}
		for _, row := range result.Series {
			node := row.Labels["node"]
			if node == "" || len(row.Samples) == 0 {
				continue
			}
			sample := row.Samples[len(row.Samples)-1]
			if !sample.Timestamp.Equal(end) || sample.Value < 0 {
				continue
			}
			if out[node] == nil {
				out[node] = map[string]float64{}
			}
			out[node][key] = sample.Value
		}
	}
	return out
}

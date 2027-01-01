package usage

import (
	"context"
	"fmt"
	"github.com/kuberight/kuberight/internal/metrics"
	"strconv"
)

// NamespaceSeries measures concurrent demand at each step. No pod aggregate
// is ever fed back into a container recommendation.
func (s *Source) NamespaceSeries(ctx context.Context, ns, resource string, w Window) (Series, error) {
	if len(ns) > 63 || !dnsLabel.MatchString(ns) {
		return Series{}, fmt.Errorf("invalid namespace")
	}
	sel := "{namespace=" + strconv.Quote(ns) + `,container!="",container!="POD"}`
	expr := "sum(rate(container_cpu_usage_seconds_total" + sel + "[" + rateWindow(w.Step) + "])) * 1000"
	unit := "millicores"
	if resource == "memory" {
		expr = "max_over_time((sum(container_memory_working_set_bytes" + sel + "))[" + promDuration(w.Step) + ":" + promDuration(subqueryStep(w.Step)) + "])"
		unit = "bytes"
	}
	data, err := s.client.QueryRange(ctx, metrics.RangeQuery{Name: "forecast.namespace." + resource, Expression: expr, Start: w.End.Add(-w.Duration), End: w.End, Step: w.Step})
	if err != nil {
		return Series{}, err
	}
	return toSeries(resource, unit, data), nil
}

package usage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kuberight/kuberight/internal/metrics"
)

func TestOwnershipGapsUsesHistoryEvaluationTimes(t *testing.T) {
	identity := attributedIdentity()
	end := identity.CreatedAt.Add(48 * time.Hour)
	identity.CreatedAt = identity.CreatedAt.Add(45 * time.Minute)
	window := Window{Duration: 180 * 24 * time.Hour, Step: 24 * time.Hour, End: end}
	plan, err := newAttributionPlan(subject, identity, window)
	if err != nil {
		t.Fatal(err)
	}
	usage := plan.historyRequests().unattributed.expression
	const owners = `count(kube_pod_owner{namespace="shop",pod=~"web\\.api-[a-z0-9]{1,10}-[a-z0-9]{5}",owner_is_controller="true"})`
	for _, tc := range []struct {
		name          string
		missingFamily bool
		aligned       metrics.RangeResult
		failure       error
		want          string
	}{
		{name: "between daily evaluations only", aligned: metrics.RangeResult{NoData: true}, want: "no matching controller samples were available at the evaluation times from 2026-10-01T00:00:00Z through 2026-10-02T00:00:00Z"},
		{name: "no historical owner", missingFamily: true, want: "Prometheus has no kube_pod_owner series"},
		{name: "owner exists but does not link", aligned: series(1), want: "check controller links"},
		{name: "probe unavailable", failure: metrics.ErrUpstream, want: "could not verify controller samples"},
		{name: "partial query", aligned: metrics.RangeResult{Warnings: []string{"partial"}}, want: "could not verify controller samples"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeQuerier{respond: func(q metrics.RangeQuery) (metrics.RangeResult, error) {
				switch {
				case q.Expression == usage:
					return steps(plan, constantSteps(1)), nil
				case strings.HasPrefix(q.Expression, "count(last_over_time("):
					if tc.missingFamily && strings.HasPrefix(q.Expression, "count(last_over_time(kube_pod_owner{") {
						return metrics.RangeResult{NoData: true}, nil
					}
					return series(1), nil
				case q.Expression == owners:
					if !q.Start.Equal(end.Add(-24*time.Hour)) || !q.End.Equal(end) || q.Step != window.Step {
						t.Errorf("owner probe used wrong grid: %+v", q)
					}
					return tc.aligned, tc.failure
				}
				return metrics.RangeResult{NoData: true}, nil
			}}
			history, err := NewSource(client).HistoryForIdentity(context.Background(), subject, identity, window)
			if !errors.Is(err, ErrAttributionIncomplete) || !strings.Contains(err.Error(), tc.want) || len(history.CPU.Points)+len(history.Memory.Points) != 0 {
				t.Fatalf("expected withheld history with %q, got %v", tc.want, err)
			}
			probes := 0
			for _, expr := range client.expressions {
				if expr == owners {
					probes++
				}
			}
			if (tc.missingFamily && probes != 0) || (!tc.missingFamily && probes != 1) {
				t.Errorf("got %d owner probes", probes)
			}
		})
	}
}

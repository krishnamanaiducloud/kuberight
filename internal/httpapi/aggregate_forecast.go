package httpapi

import (
	"context"
	"time"

	"github.com/kuberight/kuberight/internal/usage"
)

type namespaceSource interface {
	NamespaceSeries(context.Context, string, string, usage.Window) (usage.Series, error)
}

// workloadEnvelope combines UID-attributed high-water series only at shared
// timestamps. This is conservative demand at the current replica count,
// not measured concurrent pod usage. No missing container is treated as idle.
func workloadEnvelope(ctx context.Context, source attributedUsageSource, spec WorkloadSpec, subject usage.Subject, w usage.Window, resource string) (usage.Series, error) {
	series := usage.Series{Resource: resource, Unit: "millicores", Points: []usage.Point{}}
	if resource == "memory" {
		series.Unit = "bytes"
	}
	containers := append([]ContainerSpec{}, spec.Containers...)
	for _, c := range spec.InitContainers {
		if c.Sidecar {
			containers = append(containers, c.ContainerSpec)
		}
	}
	if len(containers) > 16 || len(containers) == 0 || spec.MetricIdentity == nil || spec.Replicas <= 0 {
		return series, usage.ErrAttributionIncomplete
	}
	sums := map[int64]float64{}
	for i, c := range containers {
		subject.Container = c.Name
		h, err := source.HistoryForIdentity(ctx, subject, spec.MetricIdentity.ForContainer(c.Name), w)
		if err != nil {
			return series, err
		}
		if h.ReplicaCoverage == nil || !h.ReplicaCoverage.Complete {
			return series, usage.ErrAttributionIncomplete
		}
		part := h.CPU
		if resource == "memory" {
			part = h.Memory
		}
		next := map[int64]float64{}
		for _, p := range part.Points {
			k := p.Timestamp.Unix()
			v, ok := sums[k]
			if ok || i == 0 {
				next[k] = v + p.Value
			}
		}
		sums = next
	}
	for t := w.End.Add(-w.Duration); !t.After(w.End); t = t.Add(w.Step) {
		if v, ok := sums[t.Unix()]; ok {
			series.Points = append(series.Points, usage.Point{Timestamp: time.Unix(t.Unix(), 0).UTC(), Value: v * float64(spec.Replicas)})
		}
	}
	return series, nil
}

package httpapi

import (
	"context"
	"errors"
	"github.com/kuberight/kuberight/internal/usage"
	"testing"
	"time"
)

type alignedSource struct {
	exactFakeUsage
	partial bool
}

func (a *alignedSource) HistoryForIdentity(_ context.Context, s usage.Subject, _ usage.WorkloadIdentity, w usage.Window) (usage.History, error) {
	v := float64(420)
	if s.Container == "proxy" {
		v = 35
	}
	points := []usage.Point{{Timestamp: w.End, Value: v}}
	if s.Container == "app" {
		points = append(points, usage.Point{Timestamp: w.End.Add(-w.Step), Value: 999})
	}
	return usage.History{CPU: usage.Series{Points: points}, ReplicaCoverage: &usage.ReplicaCoverage{Complete: !a.partial}}, nil
}
func TestEnvelopeJoinsExactBucketsAndExcludesCompletedInit(t *testing.T) {
	spec := WorkloadSpec{MetricIdentity: recommendationIdentity(3), Replicas: 3, Containers: []ContainerSpec{{Name: "app"}}, InitContainers: []InitContainerSpec{{ContainerSpec: ContainerSpec{Name: "seed"}}, {ContainerSpec: ContainerSpec{Name: "proxy"}, Sidecar: true}}}
	w := usage.Window{End: fixedNow, Duration: time.Hour, Step: time.Minute}
	src := &alignedSource{}
	calc := func() (usage.Series, error) {
		return workloadEnvelope(context.Background(), src, spec, usage.Subject{}, w, "cpu")
	}
	got, err := calc()
	if err != nil || len(got.Points) != 1 || got.Points[0].Value != 1365 {
		t.Fatalf("%+v %v", got, err)
	}
	src.partial = true
	if _, err := calc(); !errors.Is(err, usage.ErrAttributionIncomplete) {
		t.Fatal(err)
	}
}

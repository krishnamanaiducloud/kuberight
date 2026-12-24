package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/kuberight/kuberight/internal/benchmark"
	"github.com/kuberight/kuberight/internal/metrics"
	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/repository"
	"github.com/kuberight/kuberight/internal/usage"
)

type scaleInventory struct {
	fakeInventory
	specs map[string]WorkloadSpec
}

func (inventory scaleInventory) Workload(_ context.Context, namespace, kind, name string) (WorkloadSpec, error) {
	spec, ok := inventory.specs[name]
	if !ok || spec.Kind != kind || spec.Namespace != namespace {
		return WorkloadSpec{}, ErrWorkloadNotFound
	}
	return spec, nil
}

type scaleUsage struct {
	*fakeUsage
	histories map[string]usage.History
	rollouts  map[string][]usage.Event
}

func (source scaleUsage) History(_ context.Context, subject usage.Subject, _ usage.Window) (usage.History, error) {
	history, ok := source.histories[subject.Workload]
	if !ok {
		return usage.History{}, usage.ErrNoData
	}
	history.Subject = subject
	return history, nil
}

func (source scaleUsage) Rollouts(_ context.Context, subject usage.Subject, _, _ time.Time) ([]usage.Event, error) {
	return source.rollouts[subject.Workload], nil
}

func scaleSeries(resource, unit string, samples []float64) usage.Series {
	series := usage.Series{Resource: resource, Unit: unit, Points: make([]usage.Point, 0, len(samples))}
	for index, value := range samples {
		if !math.IsNaN(value) {
			at := fixedNow.Add(-time.Duration(len(samples)-index) * 5 * time.Minute)
			series.Points = append(series.Points, usage.Point{Timestamp: at, Value: value})
		}
	}
	series.Quality = metrics.DataQuality{
		ExpectedSamples: len(samples), AcceptedSamples: len(series.Points), MissingSamples: len(samples) - len(series.Points),
		Coverage: float64(len(series.Points)) / float64(len(samples)),
	}
	if series.Quality.Coverage < 0.9 {
		series.Quality.Issues = []metrics.QualityIssue{metrics.IssueSparse}
	}
	return series
}

// BenchmarkRecommendationFleet measures one sequential sweep of the in-process
// preview API. Only the inventory and time-series providers are synthetic.
// Run with -benchtime=1x -count=3 so each sample represents one complete fleet.
func BenchmarkRecommendationFleet(b *testing.B) {
	datasets := benchmark.Datasets(benchmark.DefaultConfig())
	histories := make([]usage.History, len(datasets))
	for i, dataset := range datasets {
		histories[i] = usage.History{
			Start: fixedNow.Add(-7 * 24 * time.Hour), End: fixedNow, Step: "5m0s",
			CPU: scaleSeries("cpu", "millicores", dataset.TrainCPU), Memory: scaleSeries("memory", "bytes", dataset.TrainMemory),
		}
	}
	for _, size := range []int{10, 50, 100, 250, 500, 1000} {
		b.Run(fmt.Sprintf("%d_workloads", size), func(b *testing.B) {
			store := repository.NewMemory(size + 1)
			provider := scaleInventory{specs: make(map[string]WorkloadSpec, size)}
			source := scaleUsage{fakeUsage: healthyUsage(0), histories: make(map[string]usage.History, size), rollouts: make(map[string][]usage.Event)}
			payloads := make([][]byte, size)
			subjects := make([]usage.Subject, size)
			for i := range size {
				index := i % len(datasets)
				dataset := datasets[index]
				name := fmt.Sprintf("%s-%04d", dataset.Name, i)
				spec := checkoutSpec()
				spec.Namespace, spec.Name, spec.Kind, spec.UID = fmt.Sprintf("team-%02d", i%10), name, dataset.Kind, "uid-"+name
				spec.Replicas = dataset.Replicas
				spec.HPAUtilizationBased, spec.KEDAEnabled = dataset.Autoscaling.HPAUtilizationBased, dataset.Autoscaling.KEDAEnabled
				current := dataset.Current
				spec.Containers[0] = ContainerSpec{
					Name: dataset.Container, CPURequestMilli: current.CPURequestMilli, CPULimitMilli: current.CPULimitMilli,
					MemoryRequestBytes: current.MemoryRequestBytes, MemoryLimitBytes: current.MemoryLimitBytes,
				}
				provider.specs[name] = spec
				source.histories[name] = histories[index]
				if dataset.RolloutIndex >= 0 {
					source.rollouts[name] = []usage.Event{{Kind: "rollout", Timestamp: histories[index].CPU.Points[dataset.RolloutIndex].Timestamp}}
				}
				// Include the cost of finding one earlier recommendation per subject.
				_, _, err := store.CreateRecommendation(b.Context(), optimizer.Recommendation{
					Cluster: spec.Cluster, Namespace: spec.Namespace, Kind: spec.Kind, Workload: name, Container: dataset.Container,
					CPURequestMilli: current.CPURequestMilli, MemoryRequestBytes: current.MemoryRequestBytes,
				}, repository.CreateOptions{Source: repository.SourcePrometheus})
				if err != nil {
					b.Fatal(err)
				}
				subjects[i] = usage.Subject{Namespace: spec.Namespace, Kind: spec.Kind, Workload: name, Container: dataset.Container}
				payloads[i], err = json.Marshal(generateRequest{
					Namespace: spec.Namespace, Kind: spec.Kind, Workload: name, Container: dataset.Container,
					Criticality: dataset.Criticality, Profile: "balanced", Window: "168h", DryRun: true,
				})
				if err != nil {
					b.Fatal(err)
				}
			}
			handler, err := NewHandler(fallbackConfig(), Dependencies{
				Provider: provider, Usage: source, Repository: store,
				Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return fixedNow },
			})
			if err != nil {
				b.Fatal(err)
			}
			latency := make([]time.Duration, size)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for i, body := range payloads {
					req := httptest.NewRequest(http.MethodPost, "/api/v1/recommendations:generate", bytes.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					resp := httptest.NewRecorder()
					start := time.Now()
					handler.ServeHTTP(resp, req)
					latency[i] = time.Since(start)
					var result struct {
						DryRun         bool
						Recommendation struct {
							usage.Subject
							CPURequestMilli, MemoryRequestBytes int64
							Assessment                          struct{ Status string }
						}
					}
					if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &result) != nil || !result.DryRun ||
						result.Recommendation.Subject != subjects[i] || result.Recommendation.Assessment.Status == "" ||
						result.Recommendation.CPURequestMilli <= 0 || result.Recommendation.MemoryRequestBytes <= 0 {
						b.Fatalf("invalid preview for %v: HTTP %d %.400s", subjects[i], resp.Code, resp.Body.String())
					}
				}
			}
			b.StopTimer()
			if count, err := store.CountRecommendations(b.Context()); err != nil || count != size {
				b.Fatalf("dry run changed repository size: count=%d want=%d err=%v", count, size, err)
			}
			b.ReportMetric(float64(size*b.N)/b.Elapsed().Seconds(), "workloads/s")
			slices.Sort(latency)
			for _, p := range []int{50, 95, 99} {
				rank := (p*size + 99) / 100
				b.ReportMetric(float64(latency[rank-1])/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
			}
		})
	}
}

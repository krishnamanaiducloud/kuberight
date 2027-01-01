package provider

import (
	"context"
	"github.com/kuberight/kuberight/internal/httpapi"
	"github.com/kuberight/kuberight/internal/optimizer"
	"github.com/kuberight/kuberight/internal/usage"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func resources(c core.Container) optimizer.ContainerResources {
	r := c.Resources
	return optimizer.ContainerResources{Name: c.Name, CPURequestMilli: r.Requests.Cpu().MilliValue(), CPULimitMilli: r.Limits.Cpu().MilliValue(), MemoryRequestBytes: r.Requests.Memory().Value(), MemoryLimitBytes: r.Limits.Memory().Value()}
}
func sidecar(c core.Container) bool {
	return c.RestartPolicy != nil && *c.RestartPolicy == core.ContainerRestartPolicyAlways
}
func schedule(p core.PodSpec) (optimizer.PodContext, int64, int64) {
	pod := optimizer.PodContext{OverheadCPUMilli: p.Overhead.Cpu().MilliValue(), OverheadMemoryBytes: p.Overhead.Memory().Value()}
	for _, c := range p.Containers {
		pod.Containers = append(pod.Containers, resources(c))
	}
	for _, c := range p.InitContainers {
		pod.InitContainers = append(pod.InitContainers, optimizer.InitContainer{ContainerResources: resources(c), Sidecar: sidecar(c)})
	}
	cpu, mem := optimizer.EffectiveRequests(pod)
	if p.Resources != nil {
		if _, ok := p.Resources.Requests[core.ResourceCPU]; ok {
			cpu = p.Resources.Requests.Cpu().MilliValue() + pod.OverheadCPUMilli
		}
		if _, ok := p.Resources.Requests[core.ResourceMemory]; ok {
			mem = p.Resources.Requests.Memory().Value() + pod.OverheadMemoryBytes
		}
	}
	return pod, cpu, mem
}
func addScheduling(record map[string]any, p core.PodSpec, labels map[string]string) {
	pod, cpu, mem := schedule(p)
	var inits []httpapi.InitContainerSpec
	var steadyCPU, steadyMemory int64
	for _, c := range pod.Containers {
		steadyCPU += c.CPURequestMilli
		steadyMemory += c.MemoryRequestBytes
	}
	for _, c := range p.InitContainers {
		inits = append(inits, httpapi.InitContainerSpec{ContainerSpec: containerSpec(c), Sidecar: sidecar(c)})
		if sidecar(c) {
			steadyCPU += c.Resources.Requests.Cpu().MilliValue()
			steadyMemory += c.Resources.Requests.Memory().Value()
			record["sidecars"] = true
		}
	}
	record["initContainers"] = inits
	record["overheadCpuMilli"] = pod.OverheadCPUMilli
	record["overheadMemoryBytes"] = pod.OverheadMemoryBytes
	record["steadyCpuMilli"] = steadyCPU
	record["steadyMemoryBytes"] = steadyMemory
	record["effectiveCpuMilli"] = cpu
	record["effectiveMemoryBytes"] = mem
	record["podBudget"] = p.Resources != nil
	record["initHeavy"] = p.Resources == nil && (cpu > steadyCPU+pod.OverheadCPUMilli || mem > steadyMemory+pod.OverheadMemoryBytes)
	record["multiContainer"] = len(p.Containers)+len(inits) > 1
	record["team"] = labels["team"]
}
func podSnapshot(p core.Pod) *usage.PodSnapshot {
	_, cpu, mem := schedule(p.Spec)
	snap := &usage.PodSnapshot{Name: p.Name, Node: p.Spec.NodeName, QoS: string(p.Status.QOSClass), Phase: string(p.Status.Phase), Reason: p.Status.Reason, CPU: cpu, Memory: mem}
	statuses := map[string]core.ContainerStatus{}
	for _, ss := range [][]core.ContainerStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses, p.Status.EphemeralContainerStatuses} {
		for _, v := range ss {
			statuses[v.Name] = v
		}
	}
	add := func(name, role string, r core.ResourceRequirements) {
		st := statuses[name]
		row := usage.ContainerSnapshot{Name: name, Role: role, Ready: st.Ready, Restarts: st.RestartCount, CPU: r.Requests.Cpu().MilliValue(), Memory: r.Requests.Memory().Value(), CPULimit: r.Limits.Cpu().MilliValue(), MemoryLimit: r.Limits.Memory().Value()}
		if st.LastTerminationState.Terminated != nil {
			row.Reason = st.LastTerminationState.Terminated.Reason
		}
		if a := st.State.Waiting; a != nil {
			row.Reason = a.Reason
		}
		if a := st.State.Terminated; a != nil {
			row.Reason = a.Reason
			if !a.StartedAt.IsZero() && !a.FinishedAt.Before(&a.StartedAt) {
				d := a.FinishedAt.Sub(a.StartedAt.Time).Seconds()
				row.Duration = &d
			}
		}
		snap.Containers = append(snap.Containers, row)
	}
	for _, v := range p.Spec.Containers {
		add(v.Name, "regular", v.Resources)
	}
	for _, v := range p.Spec.InitContainers {
		role := "init"
		if sidecar(v) {
			role = "native sidecar"
		}
		add(v.Name, role, v.Resources)
	}
	for _, v := range p.Spec.EphemeralContainers {
		add(v.Name, "debug · excluded", v.Resources)
	}
	return snap
}
func vpaTargets(o unstructured.Unstructured) map[string]map[string]int64 {
	rows, _, _ := unstructured.NestedSlice(o.Object, "status", "recommendation", "containerRecommendations")
	result := map[string]map[string]int64{}
	for _, v := range rows {
		row, ok := v.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(row, "containerName")
		if name == "" {
			continue
		}
		values := map[string]int64{}
		for _, key := range []string{"cpu", "memory"} {
			raw, found, _ := unstructured.NestedString(row, "target", key)
			if !found {
				continue
			}
			q, err := resource.ParseQuantity(raw)
			if err != nil || q.Sign() <= 0 {
				continue
			}
			if key == "cpu" {
				values[key] = q.MilliValue()
			} else {
				values[key] = q.Value()
			}
		}
		if len(values) > 0 {
			result[name] = values
		}
	}
	return result
}
func resizeAPI(resources *meta.APIResourceList) bool {
	if resources == nil || resources.GroupVersion != "v1" {
		return false
	}
	for _, r := range resources.APIResources {
		if r.Name == "pods/resize" && r.Namespaced {
			for _, v := range r.Verbs {
				if v == "patch" || v == "update" {
					return true
				}
			}
		}
	}
	return false
}
func (p *KubernetesProvider) selectWorkloads(ctx context.Context, all []map[string]any, q httpapi.CollectionQuery) []map[string]any {
	if q.Shape == "" && q.InspectKind == "" {
		return all
	}
	filtered := make([]map[string]any, 0)
	for _, r := range all {
		if q.Shape != "" && (q.Shape != "multiContainer" && q.Shape != "sidecars" && q.Shape != "initHeavy" || r[q.Shape] != true) {
			continue
		}
		if q.InspectKind != "" {
			if q.Namespace == "" || r["namespace"] != q.Namespace || r["name"] != q.Filter || r["kind"] != q.InspectKind {
				continue
			}
			spec, err := p.Workload(ctx, q.Namespace, q.InspectKind, q.Filter)
			if err == nil && spec.UID == r["uid"] && spec.SourceSpecFingerprint == r["sourceSpecFingerprint"] && spec.MetricIdentity != nil {
				pods := []*usage.PodSnapshot{}
				for _, pod := range spec.MetricIdentity.Pods {
					if pod.Snapshot != nil {
						pods = append(pods, pod.Snapshot)
					}
				}
				r["pods"] = pods
				r["inventoryWarnings"] = append(spec.Warnings, spec.MetricIdentity.ResolutionIssues...)
			}
			if p.discover != nil {
				if v, err := p.discover(ctx); err == nil && v != nil {
					r["serverVersion"] = v.GitVersion
				}
			}
			if d, err := p.client.Discovery().ServerResourcesForGroupVersion("v1"); err == nil {
				r["resizeApi"] = resizeAPI(d)
			}
			if q.IncludeNodes && p.namespace == "" {
				r["nodes"] = p.nodeFacts(ctx)
			}
		}
		filtered = append(filtered, r)
	}
	return filtered
}

type nodeView struct {
	Name           string   `json:"name"`
	CPU            int64    `json:"cpu"`
	Memory         int64    `json:"memory"`
	ReservedCPU    int64    `json:"reservedCpu"`
	ReservedMemory int64    `json:"reservedMemory"`
	DaemonCPU      int64    `json:"daemonCpu"`
	DaemonMemory   int64    `json:"daemonMemory"`
	Pods           int64    `json:"pods"`
	MaxPods        int64    `json:"maxPods"`
	Pressure       []string `json:"pressure"`
	Available      bool     `json:"available"`
}

func (p *KubernetesProvider) nodeFacts(ctx context.Context) []*nodeView {
	nodes, err := listAll(ctx, func(ctx context.Context, o meta.ListOptions) ([]core.Node, string, error) {
		r, e := p.client.CoreV1().Nodes().List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return r.Items, r.Continue, nil
	})
	if err != nil {
		return nil
	}
	pods, err := listAll(ctx, func(ctx context.Context, o meta.ListOptions) ([]core.Pod, string, error) {
		r, e := p.client.CoreV1().Pods("").List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return r.Items, r.Continue, nil
	})
	if err != nil {
		return nil
	}
	byName := map[string]*nodeView{}
	views := []*nodeView{}
	for _, n := range nodes {
		a := n.Status.Allocatable
		v := &nodeView{Name: n.Name, CPU: a.Cpu().MilliValue(), Memory: a.Memory().Value(), MaxPods: a.Pods().Value(), Pressure: []string{}}
		for _, c := range n.Status.Conditions {
			if c.Status != core.ConditionTrue {
				continue
			}
			switch c.Type {
			case core.NodeReady:
				v.Available = !n.Spec.Unschedulable
			case core.NodeMemoryPressure, core.NodeDiskPressure, core.NodePIDPressure:
				v.Pressure = append(v.Pressure, string(c.Type))
			}
		}
		byName[n.Name] = v
		views = append(views, v)
	}
	for _, pod := range pods {
		n := byName[pod.Spec.NodeName]
		if n == nil || pod.Status.Phase == core.PodSucceeded || pod.Status.Phase == core.PodFailed {
			continue
		}
		_, c, m := schedule(pod.Spec)
		n.Pods++
		n.ReservedCPU += c
		n.ReservedMemory += m
		if owner := meta.GetControllerOf(&pod); owner != nil && owner.Kind == "DaemonSet" {
			n.DaemonCPU += c
			n.DaemonMemory += m
		}
	}
	return views
}

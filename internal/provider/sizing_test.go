package provider

import (
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"testing"
)

func TestStartupOrderingAndDebugIsolation(t *testing.T) {
	c := func(name, cpu, mem string) core.Container {
		return core.Container{Name: name, Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse(cpu), core.ResourceMemory: resource.MustParse(mem)}}}
	}
	restart := core.ContainerRestartPolicyAlways
	proxy := c("proxy", "100m", "50Mi")
	proxy.RestartPolicy = &restart
	p := core.Pod{Spec: core.PodSpec{Containers: []core.Container{c("api", "500m", "256Mi"), c("metrics", "25m", "16Mi")}, InitContainers: []core.Container{c("cold", "2", "256Mi"), proxy, c("prepare", "200m", "1Gi")}, Overhead: core.ResourceList{core.ResourceCPU: resource.MustParse("10m"), core.ResourceMemory: resource.MustParse("5Mi")}, EphemeralContainers: []core.EphemeralContainer{{EphemeralContainerCommon: core.EphemeralContainerCommon{Name: "debug"}}}}}
	rec := map[string]any{}
	addScheduling(rec, p.Spec, nil)
	snap := podSnapshot(p)
	if snap.CPU != 2010 || snap.Memory != 1079<<20 || snap.Containers[5].Role != "debug · excluded" || rec["initHeavy"] != true || rec["steadyCpuMilli"] != int64(625) {
		t.Fatalf("%+v %+v", snap, rec)
	}
	p.Spec.Resources = &core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("3")}}
	if podSnapshot(p).CPU != 3010 {
		t.Fatal("pod CPU budget lost")
	}
}
func TestDiscoveryDoesNotAssumeResize(t *testing.T) {
	r := &meta.APIResourceList{GroupVersion: "v1", APIResources: []meta.APIResource{{Name: "pods/resize", Namespaced: true, Verbs: meta.Verbs{"get"}}}}
	if resizeAPI(nil) || resizeAPI(r) {
		t.Fatal("missing write verbs")
	}
	r.APIResources[0].Verbs = meta.Verbs{"patch"}
	if !resizeAPI(r) {
		t.Fatal("advertised API not detected")
	}
}
func TestOffModeGoldilocksTarget(t *testing.T) {
	v := unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"updatePolicy": map[string]any{"updateMode": "Off"}}, "status": map[string]any{"recommendation": map[string]any{"containerRecommendations": []any{map[string]any{"containerName": "api", "target": map[string]any{"cpu": "0.125", "memory": "256Mi"}}}}}}}
	a := vpaTargets(v)["api"]
	if a["cpu"] != 125 || a["memory"] != 256<<20 {
		t.Fatal(a)
	}
}

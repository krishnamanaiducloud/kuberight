package provider

import "testing"

func TestCapacityNoBatchDoubleCount(t *testing.T) {
	rows := []map[string]any{}
	for _, kind := range []string{"Deployment", "Job", "CronJob", "StatefulSet"} {
		rows = append(rows, map[string]any{"namespace": kind, "cluster": "a", "team": "core", "kind": kind, "desiredReplicas": int32(2), "effectiveCpuMilli": int64(900), "effectiveMemoryBytes": int64(288 << 20)})
	}
	g := reservations(rows)
	if len(g) != 4 || g[0].CPU != 3600 || g[3].Memory != 1152<<20 || g[3].Pods != 4 || g[1].CPU != 1800 {
		t.Fatal(g)
	}
}

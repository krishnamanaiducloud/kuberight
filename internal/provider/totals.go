package provider

import (
	"github.com/kuberight/kuberight/internal/httpapi"
	"sort"
)

// Aggregate the filtered, authorized set before pagination. Scheduled jobs
// need elapsed-time evidence and do not reserve a full month's capacity.
func reservations(rows []map[string]any) []httpapi.Reservation {
	type key struct{ scope, name string }
	groups := map[key]httpapi.Reservation{}
	for _, row := range rows {
		switch row["kind"] {
		case "CronJob", "Job":
			continue
		}
		cpu, _ := row["effectiveCpuMilli"].(int64)
		memory, _ := row["effectiveMemoryBytes"].(int64)
		count, _ := row["desiredReplicas"].(int32)
		for _, scope := range []string{"cluster", "namespace", "team"} {
			name, _ := row[scope].(string)
			k := key{scope, name}
			value := groups[k]
			value.Scope = scope
			value.Name = name
			value.Pods += int64(count)
			value.CPU += float64(cpu) * float64(count)
			value.Memory += float64(memory) * float64(count)
			groups[k] = value
		}
	}
	out := make([]httpapi.Reservation, 0, len(groups))
	for _, v := range groups {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		return out[i].Name < out[j].Name
	})
	return out
}

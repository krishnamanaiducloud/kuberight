package usage

// PodSnapshot contains only resource and status facts, never process arguments,
// image credentials, environment, labels or raw messages from the kubelet.
type PodSnapshot struct {
	Name       string              `json:"name"`
	Node       string              `json:"node"`
	QoS        string              `json:"qos"`
	Phase      string              `json:"phase"`
	Reason     string              `json:"reason,omitempty"`
	CPU        int64               `json:"cpu"`
	Memory     int64               `json:"memory"`
	Containers []ContainerSnapshot `json:"containers"`
}
type ContainerSnapshot struct {
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	CPU         int64    `json:"cpu"`
	Memory      int64    `json:"memory"`
	CPULimit    int64    `json:"cpuLimit"`
	MemoryLimit int64    `json:"memoryLimit"`
	Restarts    int32    `json:"restarts"`
	Ready       bool     `json:"ready"`
	Reason      string   `json:"reason,omitempty"`
	Duration    *float64 `json:"seconds,omitempty"`
}

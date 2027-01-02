# Integration evidence

## Container metrics and autoscalers

The timeline joins restart counters with timestamped OOM terminations by pod incarnation. Provide the pod UID, pod, namespace and container labels on kube-state-metrics. Repeated last-termination samples count once. The latest reported reason can omit earlier kills between observations. Do not treat an absent series as a healthy result. CPU Resource projections include regular and restartable sidecars. ContainerResource targets only the named container. Check ScalingActive and observed generation before trusting the controller reading.


## Sizing integrations

Kubernetes discovery checks version and the advertised resize subresource. The dashboard never tests a resize by performing one. VPA targets are read per container for comparison, including Off mode. Goldilocks requires a corresponding VPA. HPA state depends on resource metrics. Missing CFS, memory, run queue, node or start time series remain unavailable. No causal traffic, latency or cloud billing claim follows from utilization alone.

| Capability | Status | Scope |
|---|---|---|
| Kubernetes API, PostgreSQL, Prometheus | VERIFIED LIVE | WSL2 Kind inventory, SQL-backed reviews and sessions, real Prometheus queries. |
| Workload controller mapping | VERIFIED WITH FIXTURES/MOCK | Prometheus replay with rollouts, batch jobs, pod replacement and partial signals. |
| Local login and TOTP | VERIFIED LIVE | Secret-backed users, expiry, lockout, replay, versioned session cookies and role checks. |
| OIDC | VERIFIED WITH FIXTURES/MOCK | Local TLS discovery, code exchange, signed claims and group mapping. Six group names model provider arrangements. No live tenant claim. |
| OpenCost, external GitOps, webhook delivery | IMPLEMENTED UNVERIFIED | Site endpoints, branch policies, delivery and price semantics require live integration checks. |
| Minikube, K3s, Rancher, OpenShift, GKE, EKS, AKS | IMPLEMENTED UNVERIFIED | Rendered and linted profiles only. No platform-specific conformance or storage claim. |
| SAML, public provider billing, automatic per-team invoicing, GPU sizing, direct workload mutation | PLANNED | No billing adapter or workload write role is installed. Direct apply remains disabled. |
| Hosted identity, multi-zone recovery and automatic PostgreSQL failover | BLOCKED | Require approved tenants, redirect URIs, provider group mapping, a redundant database with a writer endpoint and real failure domains. |

Use Prometheus for usage. Metrics Server alone cannot supply the historical windows. Check HPA, VPA, Karpenter, LimitRange, quota, ownership and business change windows in the target environment before applying an export. The portal does not guarantee every admission or autoscaler interaction.

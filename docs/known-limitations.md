# Known limitations

This list describes the current implementation, not planned behavior. KubeRight is a release candidate. The evidence for each capability is in [production readiness](PRODUCTION-READINESS.md).

## Data and recommendations

- One installation reads one cluster: the cluster it runs in. There is no remote-cluster registration, credential lifecycle, or federation. `inventory.clusterID` labels the local source; it does not make the installation multi-cluster.
- Inventory supports namespaces, Deployments, StatefulSets, DaemonSets, unmanaged ReplicaSets, Jobs, CronJobs, HPA, KEDA objects, VPA detection, and Karpenter NodePools. Other resource kinds are absent. Optional API failures are reported as warnings.
- Prometheus is one operator-configured endpoint. There is no durable metric cache, recording-rule installer, or remote-cluster routing. Data quality depends on the cAdvisor and kube-state-metrics series that are available.
- Pressure stall information (PSI) needs cgroup v2 and Kubernetes 1.34 or later. Without PSI series, the CPU-saturation and memory-stall checks are skipped, and the other signals apply.
- CPU saturation and quota throttling are separate signals: PSI indicates task wait/pressure; CFS counters indicate quota throttling. Their presence and labels depend on the node, kubelet, cAdvisor, and Prometheus configuration. Missing signal families are unavailable, not healthy zeros. Current tests cover selected fixtures; they do not establish every vendor/runtime label layout.
- The memory-growth signal is a simple ordinary least-squares trend over working-set samples. A significant rise can hold reductions and be described as a possible leak, but it is not a memory-leak detector or classification engine. It does not separate retained objects from cache warm-up, demand changes, garbage collection, native memory, or other causes; there is no validated leak precision, recall, false-positive rate, or detection delay. Never label a leak confirmed from container metrics alone.
- The recommendation assessment exposes a linear working-set time-to-limit estimate and approximate slope-based fast/slow bounds only when trend and data-quality gates pass. This is not a calibrated prediction interval, OOM probability, or guaranteed OOM time. The implementation has deterministic synthetic regression tests and a microbenchmark, but no held-out Kubernetes container-trace accuracy study; treat it as an investigation signal.
- Runtime-aware sizing is currently JVM-specific and uses detected image/command/environment hints to apply conservative sizing constraints. It does not collect JVM heap/GC/direct-buffer evidence or provide runtime-specific diagnostics for Java, Node.js, Python, Go, .NET, Kafka, MongoDB, or Redis. Image names alone do not prove runtime settings.
- Restarted containers are classified using the last-termination reason together with its timestamp, so a persistent old `OOMKilled` reason does not count as a new OOM in every later lookback window. The KubeRight count represents containers whose latest termination was OOMKilled in the window, not every repeated kill within one container; when a restart cannot be correlated with timestamped reason evidence, OOM availability is false and reductions are held. Pod events and node pressure can also be observed, but these signals do not establish whether an OOM came from a container limit, node OOM, JVM heap, native allocation, page cache, traffic, or an application leak. Correlation is not root-cause proof.
- Replica-aware attribution protects the busiest attributed replica and carries per-replica lifecycle/evidence data. It does not diagnose traffic-routing imbalance or prove every replica-level scenario; workload averaging must not be presented as proof of balanced load.
- Recommendation assessment is structured and deterministic, with current/final quantities, safety-margin breakdown, validation windows, held-out checks, compatibility checks, autoscaler/QoS effects, forecast context, and reasons. This does not yet constitute every requested ranked root-cause hypothesis, alternative action, validation plan, or rollback criterion. Risk/confidence labels are not calibrated probabilities unless explicitly supported by a cited validation study.
- Node groups are identified from provider labels and annotations, and OpenShift MachineSets from Machine objects. Node-group minimum and maximum sizes are read from OpenShift MachineAutoscalers and from the status ConfigMap that Cluster Autoscaler writes. Cluster API and OpenShift groups match that status exactly; EKS, GKE, and AKS groups match it by the provider's naming convention, so those limits are marked inferred. Groups without a visible minimum, including those scaled by the GKE and AKS node-pool autoscalers outside the cluster, may not shrink as far as the estimate shows.
- Node impact is a requests-based bin-packing estimate, not a scheduler or autoscaler simulation. It honors taints and tolerations, nodeSelector, required node and pod affinity, required pod anti-affinity, DoNotSchedule topology spread, and PodDisruptionBudgets that allow no evictions. Pods those budgets protect are assumed to stay on their current nodes, although a rollout may move them. Namespace selectors in pod affinity terms are treated as selecting every namespace. Hostname spread is approximated by a per-node cap. Preferred affinity, ScheduleAnyway spread, matchLabelKeys, and pods that no supported controller owns are not modeled.
- Recommendation provenance and the 24-hour expiry bind advice to an observation window and a workload identity. Approval rechecks the live UID, generation, resource-spec fingerprint, container, and current requests and limits. It does not rerun the analysis or prove future safety. Caller-supplied recommendations are not checked against a live workload.
- There is no GPU model, no workload dependency model, and no joint optimization of CPU, memory, replicas, and nodes.

## Read-only operation and GitOps

- KubeRight never changes workloads. Acting on an approved recommendation (a GitOps pull request, the exported patch, or a `kubectl` command) is up to you. The opt-in apply mode of earlier releases, with in-place resize and automatic rollback, was removed; its endpoints answer `410 Gone`, and `KUBERIGHT_OPERATION_MODE=apply` falls back to `recommend` with a startup warning.
- Verification judges whether a pod runs the approved values from the pod's spec and its resize conditions (Kubernetes 1.33 or later), not from the container's cgroup. An `OnDelete` workload whose pods are never recreated or resized stays `not_applied` indefinitely.
- After a change, KubeRight compares OOM kills, restarts, throttling, and optional latency against the period before it. A regression is reported (verification status, webhook, and alert) but not undone: restoring the previous resources is up to you. A full verdict needs at least one hour of history after the change. Severe signals (OOM kills, restarts, and throttling or pressure that is high and rising) are checked from five minutes after the change is first observed, and the first observation happens at a full verification pass, up to `verification.interval` after the rollout. A regression is caught only after it has happened, and gradual regressions wait for the hourly verdict.
- Pull requests can be opened on GitHub, GitLab, and Gitea or Forgejo. KubeRight edits only the resources of the named container, in a Kubernetes manifest file or at an annotated key of a Helm values file. It does not merge or reconcile pull requests. Chart templates, Kustomize patches, and values spread across several files are not edited. The live pull-request test was against Gitea; GitHub and GitLab are covered by contract tests.

## Cost and FinOps

- Savings are estimates of requested CPU and memory over 730 hours, priced from configured unit prices or OpenCost. A lower request is not a lower bill until nodes are removed. They are not invoices or realized savings. Node impact reports three amounts separately: the request reduction; feasible savings from the nodes the packing frees within node-group minimums, priced at unit prices for their allocatable CPU and memory rather than instance prices; and billing, which is not measured.
- There is no cloud-billing ingestion, shared-cost allocation, discount, reservation, or spot-rate accounting, chargeback ledger, budget enforcement, or carbon model.

## Persistence and high availability

- External PostgreSQL stores recommendations, reviews, policies, fleet scans, verification outcomes, the webhook outbox, and the audit trail, and can be shared by replicas. The chart does not deploy PostgreSQL, create users, rotate credentials, or schedule backups. A backup and restore was tested once, manually.
- Without a database, the in-process repository loses its state at restart and cannot be shared, so the chart rejects API scaling without `database.enabled=true`.
- Migrations are applied forward by a pre-install or pre-upgrade hook, and serving pods require an exact schema match. Down migrations are tested but not exposed as a command. A Helm rollback after a migration needs a restore from backup or a roll-forward; see the [runbook](operations-runbook.md).
- The audit table rejects update, delete, and truncate, but it is not WORM storage. A privileged database operator can still change it, and there is no external audit sink or retention workflow.
- No availability SLO, failover test, recovery-point objective, recovery-time objective, or long-running scale result has been established.

## Forecasting and notifications

- Forecasts are advisory. They never authorize or trigger a Kubernetes change.
- Forecasts run inside the API process with no separate service. The engine keeps no model state between requests, so every forecast refits its candidate models on the history it is given; at most as many forecasts run at once as the process has CPUs (at least two).
- A forecast is made only from history with no gap longer than three steps; earlier history before such a gap is dropped. It never forecasts further ahead than the history behind it, so 30- and 90-day horizons need Prometheus retention of at least that long, which OpenShift's default 15-day retention does not provide.
- Forecast accuracy is measured per series by rolling-origin validation and reported with every forecast. When the history is too short to validate any model, a naive forecast is labelled as a fallback with unmeasured accuracy.
- On 188 Bitbrains VMs, the engine's 90% intervals covered 92.3% (91.0–93.6) of held-out hours for CPU and 92.4% (91.2–93.5) for memory. Its point forecast beat seasonal naive on 60% of VMs for CPU and 81% for memory, but on CPU its median WAPE (14.6%) was higher than seasonal naive's (12.9%), because where it loses it loses by more. VMs with abrupt level shifts remain the weakest case. These are virtual machines, not containers.
- With the PostgreSQL store, webhook events are written to an outbox, retried with backoff, dead-lettered after a rejection or ten attempts, and can be replayed. Delivery is at least once: an event delivered just before a crash can be sent again with the same delivery ID. The outbox write is not in the same transaction as the change it reports, so a database failure between the two loses the event to the in-memory fallback queue. Without PostgreSQL, webhooks use a process-memory queue of 256 events that a full queue or a restart can lose.
- Dedicated alert rules for memory-leak suspicion, time-to-limit, CPU saturation, and replica imbalance are not currently established. Existing post-change regression alerts should not be interpreted as continuous detection of these conditions.

## Security and operations

- TLS termination, cross-replica rate limiting, web-application firewalling, and certificate rotation are external responsibilities.
- KubeRight has no sign-in, like Goldilocks. Anyone who can reach its Service, Route, or Ingress can read the cluster inventory, generate recommendations, and approve or reject them, and every action is audited as the one anonymous identity `system:anonymous`, so the audit trail cannot say who acted. Access control is the network's job: keep KubeRight on a port-forward, or restrict the Route or Ingress.
- The OpenShift profile has not been tested on an OpenShift cluster: the manifests are schema-checked and dry-run against Kubernetes 1.35, but the Route and monitoring access have not run there.
- `/healthz`, `/readyz`, and `/metrics` should not be exposed publicly. Optional per-recommendation metrics reveal workload labels and are disabled by default.
- The default NetworkPolicy isolates ingress but not egress. With `networkPolicy.egressIsolation`, DNS is allowed automatically, and the chart refuses to render without the Kubernetes API server addresses in `networkPolicy.kubernetesAPI.cidrs` or an explicit rule for them. PostgreSQL, Prometheus, OpenCost, Git hosts, and webhooks still need explicit rules. Egress isolation has been rendered and schema-checked but not tested on a live cluster.
- No external penetration test has been performed.

## Packaging and compatibility

- The OpenShift profile was tested on Kubernetes with OpenShift's restricted settings and Route CRD, not on an OpenShift cluster. It is not certified. EKS, AKS, and GKE have no provider-specific integration tests.
- ARM64 images are built, scanned, and run under QEMU in CI, not on native ARM64 hardware.
- A chart `appVersion` does not prove that an image tag exists. Use the digests recorded by a successful release workflow and verify their signatures and attestations.
- The OpenAPI file is checked against the routes in CI but is not served by the API.
- The chart requires Kubernetes 1.35 or later. Versions other than those tested in CI are unverified.
- The `/api/v1` compatibility policy is in the README. After the first release tag, CI runs `scripts/check-openapi-compat.py` against the newest earlier release reachable from `main`. It checks contract shape, not behavior or semantic changes, so release review remains required.

## Measuring recommendation safety

### Reading an assessment

KubeRight queries Prometheus for resource counters and working-set samples,
attributes them to the owners of the selected workload and resolves its current
configuration through the Kubernetes API. Inspect the workload generation,
container, time window, desired replicas and coverage before comparing runs.
The service never edits workloads. A human or external test harness owns
all changes to resource settings.

* CPU usage is a rate in cores multiplied by 1,000. A throttling ratio uses
  throttled CFS scheduling periods divided by total periods. Both counters need
  paired observations with a positive denominator. A measured zero numerator
  differs from a missing sample. The interval P95 can hide a short burst.
  Inspect the maximum alongside the mean and P95.
* Memory sizing uses working-set bytes. RSS, cache and total usage measure
  different aspects of memory. Use 1,048,576 bytes per MiB and 1,073,741,824
  bytes per GiB. A rising working set can reflect warm-up, garbage collection,
  traffic or caching. A projected crossing of a configured limit is uncertain.
  Verify a suspected leak with runtime diagnostics.
* Missing replicas, mismatched identities or incomplete termination history
  can prevent a reduction. Exit code 137 alone cannot prove OOM. Compare the
  pod UID, termination reason, restarts and cgroup memory events. Investigate
  missing telemetry before changing requests or limits.
* A hold, insufficient evidence, high risk or no material change is a reason
  to keep the original configuration. A recommendation still requires
  review. HPA utilization depends on the request, so changing requests can
  also change the replica count.

### Evaluating predictions

The sizing replay trains on the initial 70% of paired observations and checks
the remaining samples. Full-window events and forecasts cannot inform this
historical decision. The actual recommendation retains current safety checks.
A deployment can change memory independently of CPU.

The forecast engine evaluates earlier training folds with their own
preprocessing and keeps a later holdout for scoring. Use the 15-minute step
for 15- and 30-minute horizons. Longer horizons require correspondingly
longer histories. Check sample count, horizon, mean absolute error, bias
and interval coverage. WAPE is total absolute error divided by total
absolute observations. Zero total usage makes WAPE undefined. Confidence
describes evidence quality and cannot substitute for measured error.

### Testing cost and impact

Monthly requested cost uses 730 hours times the measured replica count times
the sum of CPU cores times the core-hour price and requested GiB times the
GiB-hour price. Compare both configurations with one price snapshot. Annual
projection assumes twelve identical months. Incomplete prices and missing
replica counts must not create savings. An OpenCost blend uses matched
resource-hours and charges. Check the reported price source.

Before applying an eligible recommendation, copy the workload into an
isolated namespace, preserve workload data, warm-up and offered traffic,
and compare repeated trials against the original. Record confidence
intervals, latency percentiles, throughput, errors, throttling, OOM events,
restarts and replica counts. A shorter request alone does not demonstrate
a lower bill. Node consolidation depends on constraints and verified billing
requires provider data.

### Reproducing deterministic checks

```bash
go test -count=1 -race ./internal/usage ./internal/optimizer ./internal/forecast ./internal/benchmark ./internal/pricing ./internal/httpapi
bash scripts/attribution-replay.sh
python3 scripts/verify-openapi-contract.py
npm ci --prefix web
npm test --prefix web
npm run test:e2e --prefix web -- --retries=0
```

Use the configured PostgreSQL test URL for the full repository suite.
The attribution replay needs Prometheus and promtool on PATH. Keep live,
historical and synthetic evidence separate. Synthetic traces cannot validate
a production service-level objective.

# 0.1.0-rc.20.1 local candidate

The stress candidate is under local evaluation. No public certification is claimed. The KSV-0125 registry warning remains visible. Rescan the final immutable release image and verify both signatures before promotion. Installation examples target the candidate. Verify registry availability and the exact version on Artifact Hub before use.

# KubeRight 0.1.0-rc.19.1 candidate

January 1, 2027. Tests target Linux amd64 and Kind v1.37 on a single WSL host with two workers. The candidate is not certified for distribution by this file. Check the signed release assets and Artifact Hub separately.

## Reproduce the container checks

Use an isolated namespace with Prometheus, Kubernetes inventory, shared PostgreSQL and a test identity. Apply `tests/sizing/kind.yaml` and `tests/sizing/load.yaml` there. They create two sample Deployments, a fixed-size HPA, Jobs, and a suspended CronJob. The second fixture generates bounded CPU bursts under limits. It runs real Python and a shell CPU burst representing JVM-like startup. It does not benchmark a Java runtime. The load test has no credentials, host mounts or requirement to exhaust a node.

From `web/`, install locked dependencies and Playwright Chromium. Set `SINGLE_URL`, `HA_URL`, `SIZING_NAMESPACE` and an existing private `RESULTS_DIR`. Run `node ../tests/sizing/browser.cjs` against demo profiles with 720 model hours, USD 0.045 per core-hour and USD 0.006 per GiB-hour. Use the live Playwright configuration separately for application-wide checks.

## Interpretation

- The container fixture demonstrated 320m steady CPU, 900m scheduling CPU, 288 MiB scheduling memory, 1.8 cores and 576 MiB for two replicas. Desktop and mobile scenarios checked the USD 60.75 baseline. The burst container showed CFS throttling. A one-second and a two-second init had no samples.
- The application reported resize discovery without write access. RBAC rejected patches to deployments and pods/resize. Configuration, Git and 19 sampled objects were unchanged across the review and download exercise. Internal review and audit records are expected.
- Earlier candidate builds passed eviction, upgrade, database recovery and rollback exercises. The isolated database restored six matching rows. The same authenticated session returned HTTP 503 during loss of the database and HTTP 200 after recovery.
- Trend, weekly and daily patterns, spike, holdout, scheduling order, debug exclusion, VPA targets, OOM and pressure safeguards use deterministic tests. The HPA target was unavailable on this Kind host. The sample has no production SLO integration.
- Live OIDC tenants, physical pressure and evictions caused by resource exhaustion, actual HPA or VPA control loops, long-horizon field accuracy, managed clouds, multi-zone failover and realized invoices remain outside the evidence. Automatic apply is disabled. Use [methodology](model.md) and [operations](operations-runbook.md) for the safe review workflow.

---

# KubeRight release candidate 0.1.0-rc.18.1

January 1, 2027. Evidence scope is Linux amd64, WSL2 and Kubernetes 1.37 on a single Kind host with two workers. These candidate checks precede publication. See the GitHub release for any subsequent distribution checks.

| Area | Candidate evidence |
|---|---|
| Go and browser | 809 Go test cases and subtests passed. Two conditional attribution entry points ran separately with Prometheus. 110 Playwright fixture cases and 48 browser checks in each of single and HA mode passed. |
| Helm | 192 expected outcomes with Helm 3.22.2 and 4.3.3, including negative cases. Other distributions have rendering evidence only. |
| Authentication | 31 TLS API checks including session revocation, lockout, TOTP replay, CSRF and role denial. Twelve TLS mock OIDC cases. |
| Availability | An initial authenticated drill observed 398 reads and 80 committed writes across pod eviction, upgrade and rollback. These were changes to configuration on one host. Database unavailability returned 503 and the session and writes recovered after restart. |
| Pricing | Independent request-cost arithmetic, synthetic over- and under-provisioning, competing reviews and idempotent creation. The model has no invoice evidence. |

The initial inventory filter matched every namespace through a hidden cluster label. Filtering now ignores internal identities and applies explicit cluster scope separately. A local port-forward pointed at a terminating pod during a test, so subsequent tests wait for rollout and reconnect to a ready pod. Service continuity measurements use an independent in-cluster process and fresh HTTPS connections.

See [capability limits](adapters.md) and [methodology](model.md). The matrix samples workflows and failure modes. It cannot establish exhaustive interactions, long-term forecasting accuracy, multi-zone resilience, complete WCAG compliance or universal cloud operation.

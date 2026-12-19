# Validation evidence

Only commands actually executed are listed. Later rounds supersede earlier rows for the same gate.

## Structured CPU constraint follow-up - 2026-12-18 (local working tree)

**Scope:** worktree based on `codex/kuberight-rc14-local-release-prep` at
`9fb0d7e5730bedf610bb780413bf702c31be5c63`. This follow-up adds optional
`assessment.cpuConstraint` evidence for quota throttling, CPU wait pressure,
and CPU limit saturation. `unknown` means no source is available;
`not_observed` means available evidence stayed below thresholds. This is
symptom evidence, not root-cause attribution. Optionality preserves older
stored assessments and API clients.

| Gate | Result |
|---|---|
| Optimizer | Go 1.27.5 `go test -race ./internal/optimizer` and `go vet ./internal/optimizer` passed, including quota-only, PSI-only, limit-pinned, combined, measured-zero, and unavailable-evidence cases. |
| Dashboard | Node 26: `npm ci` (296 packages), lint, typecheck, 26 test files / 75 unit tests, and production build passed. |
| Browser | The recommendation-evidence Playwright test passed on desktop and mobile (2/2) with CI's two-worker configuration. A full 58-case run was not completed in this follow-up. |
| API contract | `scripts/verify-openapi-contract.py` passed (54 operations, 19 dashboard endpoints, 6 critical schemas); comparison to `origin/main` found no breaking `/api/v1` changes. |
| Local image security | Local linux/amd64 production image; Trivy 0.77.0 scanned all severities (UNKNOWN through CRITICAL), OS and Go binary: 0 findings. Grype 0.124.0: no vulnerabilities, including negligible. Image digest `sha256:820fdb42960d298e9eb33e4b53c3c5553eb032b031b5412357b09d16ff172424`. This is a local single-architecture build, not a published artifact. |
| Runtime smoke | Exact local image ran read-only as UID 65532 with `/tmp` tmpfs. `/healthz`, `/readyz`, `/api/v1/version`, and the embedded dashboard returned healthy responses/HTTP 200. |
| Disposable Kind sample | Loaded the local image into the existing disposable RC14 Kind cluster and upgraded only the `kuberight` release. KubeRight reported ready; `/api/v1/workloads?namespace=samples` returned both healthy `sample-api` and `sample-web` Deployments. No sample workload was changed. |
| Live browser | Not verified. The WSL Playwright live runner timed out at the WSL service boundary; the local browser-access host also reported unavailable. Direct Windows HTTP checks to the forwarded dashboard and API succeeded. |
| Publication | No GitHub Actions workflow, tag, release, public image/chart push, or Artifact Hub update was run. RC14 remains local-only. |

This evidence validates the focused feature path; it does not establish
production readiness, a live OpenShift deployment, representative accuracy,
or independent security review. The live browser gate remains open.

## RC14 local validation - 2026-12-18 (`8cbdc878ddcb88dc94c99bf6835d0f72db046a4e`)

This is local WSL2 evidence for the RC14 candidate branch. No GitHub Actions
workflow was started, and RC14 was not tagged, signed, or published. These
results do not replace the trusted GitHub release workflow or production
signoff.

| Gate | Result |
|---|---|
| Go modules, vet, race suite | `go mod verify`, `go vet ./...`, and `go test -race ./...` passed in Go 1.27.5. |
| Dashboard | Node 26.13.1 `npm ci`, lint, typecheck, production build, and 74 unit tests passed. |
| Browser | 58 Playwright desktop/mobile Chromium E2E tests passed; after deployment, both live Playwright tests passed, including axe WCAG 2.1 AA checks. |
| Helm and manifests | Helm 4.3.1 strict lint passed; all six profiles rendered; committed manifests passed `scripts/render-manifests.sh --check`. Chart `0.1.0-rc.14.1` packaged and installed from the `.tgz`. |
| Release workflow | actionlint passed for release and Artifact Hub metadata workflows. Registry probe unit tests passed 4/4; RC13 registry lookup returned present and RC14 returned missing. |
| Production image build | WSL2 Buildx built production only for linux/amd64 and linux/arm64 with provenance and SBOM attestations. OCI index digest `sha256:efaaa6147235a5dc1b6e7bb98225739bef15c7873c6fae694fb3d317806089c4`; amd64 manifest `sha256:9dfee541ea0a619e725c471f1f20b6002fabbc3fd1d9cd05c977f8e7a7516c3a`; arm64 manifest `sha256:30868020ff0b9e2fd41247ad1f8268763ee1bc55cf7050db87eb8e2ff50d41a6`. |
| Image security | Trivy 0.77.0, UNKNOWN through LOW, OS and libraries: 0 findings on both architectures, 59 packages inventoried each. Grype: 0 matches on each architecture. SPDX SBOMs each contain 60 packages. |
| Runtime smoke | Exact local amd64 and emulated arm64 images ran read-only with `/tmp` tmpfs; `/healthz` and `/readyz` returned HTTP 200 on both. |
| Local cluster | Packaged chart deployed on a fresh Kind 1.37 cluster with the cluster-wide read-only profile. KubeRight, `sample-web`, and `sample-api` were Ready; inventory API returned available=true and 7 workloads. |
| Live application | `/api/v1/version` reported `0.1.0-rc.14`, commit `8cbdc878ddcb88dc94c99bf6835d0f72db046a4e`; live browser tests confirmed the inventory UI, no sign-in prompt, no serious accessibility findings, and the complete favicon set. |
| Artifact checksums | OCI archive SHA-256 `80b773dd57d7a4cf3f93fc53dacf4b2213a86a39dfba3744dc844d079fecd647`; Helm chart SHA-256 `5b3cebff3c31ed189278906ec1ba21d62b1ec3b3186165e375109f5efaabe28c`. |

The reports, both SPDX SBOMs, the multi-architecture OCI archive, the packaged
chart, and a sanitized summary are in the local bundle generated for this run.
They are unsigned local validation artifacts; no public digest, signature,
GitHub release URL, or Artifact Hub package URL exists for RC14. RC13 remains
the latest published version. Production readiness remains **NO-GO** pending
the external OpenShift, security boundary, penetration assessment, and
recommendation accuracy/performance evidence described in
[PRODUCTION-READINESS.md](PRODUCTION-READINESS.md).

## Production image rebuild - 2026-12-18 (`60d1e67d3cbc56c3fda544e7a725c488c7591385`)

From the exact source commit above, WSL built and pushed production OCI image
`docker.io/mohankrishna999/kuberight:0.1.0-rc.13-build.60d1e67`, amd64 + arm64,
index digest `sha256:f2ee7ba692df90f622dd38039ec9e9d99760c885a7050f4b270b26a8b7641af0`.
Trivy 0.77.0 scanned OS and library packages at severities UNKNOWN through LOW
on both platform archives: zero vulnerability entries. Grype reported zero
matches on both platform images. Syft SPDX SBOMs were generated for both
architectures; BuildKit provenance and SBOM attestations were preserved during
the ORAS copy. A fresh all-severity Trivy scan of the remote digest returned zero
findings for amd64 and arm64. The pushed image was pulled and run on both
architectures; `/healthz` returned `{"status":"alive"}` and `/readyz` returned
`{"status":"ready"}` with only optional Prometheus and usage-metric providers
unconfigured. Docker `load` timed out on its first attempt, but the subsequent
remote pull confirmed the same multi-arch index digest and both child manifests.
No keyless signature was created. The debug variant was excluded:
Grype found three High and one Low glibc findings in its pinned BusyBox base on
each architecture. Existing RC.13 runtime smoke results are recorded below and
refer to the earlier published image digest, not this rebuild.

## Current candidate — 2026-12-13 (`9c9823629b708667517c5edb9d7435cca811b8f7`)

**Scope and environment:** Local working tree based on the commit above; Windows host with WSL2/Linux container tooling; Node 26, Go 1.27.5, PostgreSQL 18, Helm, disposable Kind 1.37.0, Docker/buildx, Trivy, Grype, Syft, and QEMU/binfmt for arm64 execution. These results are not a hosted CI run on a reviewed commit. Temporary Kind clusters and database resources were removed; no image, chart, or release artifact was published.

| Gate | Command / procedure | Result and count |
|---|---|---|
| Backend | `go vet ./cmd/... ./internal/...`; `go test -race -coverprofile=/reports/kuberight-coverage-20261213 ./cmd/... ./internal/...` with `KUBERIGHT_TEST_DATABASE_URL` set to disposable PostgreSQL 18 | All listed packages passed; 76.4% aggregate statement coverage. Exact package/test-case and skipped-test counts were not captured; no failure was reported. |
| Frontend | `npm ci && npm run lint && npm run typecheck && npm test -- --reporter=dot && npm run build && npm audit --audit-level=low` | All commands passed; 22 test files / 61 tests; zero npm audit findings. |
| Browser/accessibility | Playwright workflow suite on desktop and mobile using 2 workers | 50/50 passed. An earlier 12-worker run under concurrent load hit timeouts/ENOMEM and was rerun successfully with the workflow's 2-worker setting. |
| API contract | `scripts/verify-openapi-contract.py` and OpenAPI spec validation/parity | Passed: 53 operations, 19 dashboard endpoints, 6 critical schemas. |
| Helm/manifests | `helm lint --strict`; profile rendering; `scripts/render-manifests.sh --check`; Kubeconform | Helm and deterministic render checks passed. Kubeconform: 37 resources valid; 2 extension resources skipped because schemas were unavailable. |
| Vulnerability checks | `govulncheck`; `pip-audit`; `npm audit --audit-level=low`; Trivy; Grype | No findings in the executed scopes: Trivy zero HIGH/CRITICAL; Grype no vulnerabilities. This is local evidence. |
| Secret scanning | Gitleaks repository-history scan | 190 commits scanned with no findings. A separate scan of ignored local dependency/test artifacts reported 7 patterns; these artifacts are outside tracked source and are not described as clean. |
| Image and SBOM | Build production/debug linux/amd64 and production linux/arm64; Syft SPDX generation; run containers read-only as UID 65532 | All requested local builds and health smokes passed. `/healthz` and `/readyz` returned HTTP 200. arm64 ran under QEMU/binfmt, not native hardware. No publish. |
| Kubernetes sample integration | Fresh disposable Kind 1.37.0 with Prometheus, kube-state-metrics, two nginx replicas, and CPU worker; query inventory/metrics/readiness; call dry-run recommendation; check RBAC | Inventory, metric integration, readiness, service HTTP 200 and dry-run path passed. ServiceAccount could list workloads and could not patch Deployments. Sparse sample history produced a guarded low-confidence/high-risk result; this is not accuracy evidence. Disposable cluster removed. |
| OpenShift | Attempted environment discovery and local profile render | **Blocked, 1 environment gate:** only Kind context available; `oc`, CRC, and `openshift-install` unavailable. Profile rendered but no live OpenShift apply or test. |
| Release/hosted CI | No hosted CI run or publish performed for this candidate | **Not run:** reviewed CI, signed release, published digest verification. `0.1.0-rc.12` remains held. |
| Security boundary | No external test or production gateway verification performed | **Not run:** penetration test, TLS/gateway enforcement, bypass-path review. No in-app sign-in is implemented; network access control is an operator responsibility. |
| Performance/operations | No candidate scale benchmark or live upgrade/rollback/restore rehearsal in this validation round | **Not run:** 10/100/500/1000 workload benchmark, latency/availability SLO, RPO/RTO, current-candidate DB upgrade/rollback/backup-restore proof. |

**Disposition:** Local code, UI, contract, chart, image, and disposable Kubernetes smoke gates passed. Production release acceptance remains **NO-GO / HELD** pending reviewed hosted CI, real OpenShift validation, external security and gateway verification, representative Kubernetes accuracy/performance evidence, and release signing/publication checks. The local runbook under `C:\Mohan\my_repo\git-hub\runbook\AGENT_MEMORY\kuberight.md` contains additional machine-specific cleanup and sample-app details; it is intentionally not part of the repository.

## Working-tree implementation addendum â€” 2026-12-13

The following checks were run after the memory-risk implementation in the local working tree; they are not evidence from hosted CI or a reviewed commit:

| Gate | Command / procedure | Result |
|---|---|---|
| Go | `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...` | All passed locally. No disposable PostgreSQL URL was configured for this pass, so this does not replace the PostgreSQL-backed integration evidence above. |
| Frontend | Node 26: `npm ci`, `npm run typecheck`, `npm run lint`, `npm test -- --reporter=dot`, `npm run build`, and Playwright | `npm ci` completed with zero audit findings; typecheck/lint passed; 22 test files / 61 unit tests passed in 394.29s; production build passed; Playwright desktop/mobile suite passed 50/50 in 55.2s using 2 workers. Browser dependencies were installed in the disposable validation container. |
| OpenAPI | `python3 scripts/verify-openapi-contract.py` | Passed: 53 operations, 19 dashboard endpoints, 6 critical schemas. |
| OOM timestamp attribution | `scripts/attribution-replay.sh` against temporary Prometheus 3.16.0.2-patched with synthetic lifecycle fixtures | 14 replay scenarios passed, including stale persistent OOM reason excluded, replaced-revision OOM retained, and timestamped OOM timeline classification. This validates query behavior on synthetic series, not production event-history completeness. |
| Production/debug images | Docker `--target production` and `--target debug`; read-only smoke as UID 65532 | Both current working-tree images built locally. `/healthz` and `/readyz` returned HTTP 200 for both with a read-only root filesystem and a temporary writable `/tmp`. Image IDs: production `sha256:9e902cba54f0a496348c009005f6f8690e5a9c4406a2102fc67bd5ec2d5ddb01`; debug `sha256:c23ef2d72833ce4516c499c609fc90374abccc65f15012668c78427d14b554f4`. Not published. |
| Image security and SBOM | Trivy HIGH/CRITICAL gate and Grype `--fail-on high` on both local images; Syft SPDX generation | Trivy reported 0 OS and Go binary vulnerabilities in both images; Grype found none. SPDX SBOMs generated under local `/tmp`; no signed or published artifacts. |
| Memory-risk benchmark | `go test ./internal/optimizer -bench=BenchmarkAssessMemoryRisk -benchmem -run=^$` | 64,174 iterations; 18,128 ns/op; 168 B/op; 6 allocs/op on Intel Core Ultra 9 290HX Plus, WSL Linux/amd64. This measures analysis overhead only, not diagnostic accuracy. |
| Diff hygiene | `git diff --check` | Passed; only Git line-ending warnings were reported for edited frontend files. |

The memory-risk API distinguishes missing memory PSI from a measured zero and the dashboard labels this as a suspicion/trend rather than a confirmed leak. The limit crossing estimate is synthetic-test-covered but not validated against Kubernetes container traces. Release remains HELD; OpenShift, advanced alerts, runtime-specific telemetry, OOM causal hypotheses, broad accuracy/scale benchmarks, and reviewed CI remain open.

## Advanced resource-intelligence brief — 2026-12-13 (`9c9823629b708667517c5edb9d7435cca811b8f7`)

**Activity:** Documentation/source capability audit only. Targeted code searches and reads covered `internal/usage`, `internal/optimizer`, `internal/forecast`, `internal/stats`, `internal/provider`, `internal/correlation`, `internal/httpapi`, relevant frontend evidence components, OpenAPI schemas, and current architecture/limitations docs. No feature implementation, unit test, integration test, benchmark, or fault injection was run for this brief. Test pass/fail/skipped counts for these new scenarios: 0 executed. Environment: same local candidate and workstation context as above.

| Requested evidence area | Audit result | Follow-up |
|---|---|---|
| CPU saturation vs CFS throttling, PSI, and resource constraints | Existing throttling, PSI, peak, policy, and reduction safeguards found. Metric availability depends on exporter/cgroup support. | Add tests for severe throttling with low averages, CPU pressure without throttling, missing PSI, limit-pinned demand, and node contention; preserve thresholds absent benchmark evidence. |
| Memory growth and leak diagnosis | OLS memory growth trend and safety hold found; no evidence of a validated leak classifier. | Validate against cache warm-up, GC cycles, traffic/demand shifts, restart boundaries, and stable-demand growth; report false positives/negatives and detection delay. |
| Predictive OOM/time-to-limit | No dedicated validated limit-crossing time or OOM probability found in inspected API/optimizer paths. | Add only with complete identity/coverage, sufficient history and calibrated uncertainty; validate against held-out Kubernetes container traces. |
| OOM event and cause evidence | OOM status/events, restart history, and node pressure evidence found. | Test persistent last-termination metrics and identity/time deduplication; do not infer root cause without independent evidence. |
| Runtime awareness | JVM configuration hints affect sizing. Runtime heap/GC/native telemetry and diagnostics for the requested runtime families were not found. | Keep runtime metrics optional; report unavailable data; add runtime-specific support only with validated signal semantics and safe sizing tests. |
| Replica-aware evidence | Historical pod attribution, time coverage, per-replica evidence, and busiest-replica sizing protections found. | Add explicit imbalance and missing-replica regression cases and measure on representative container traces. |
| Explanation/calculation transparency | Structured assessment exposes recommended/current values, margins, checks, validation windows, out-of-sample results, forecast, autoscaler/QoS information, and deterministic explanation strings. | Prove calculation reproducibility and API/dashboard parity; add counterevidence, ranked hypotheses and explicit operator validation/rollback instructions before claiming the full expanded contract. |
| Alerts and performance | Regression alerting/notifications exist; no validated advanced leak/time-to-limit/replica-imbalance alert set or overhead benchmark was established. | Test alert deduplication, cooldown and recovery; measure CPU/memory overhead and benchmark detection quality. |

**Disposition:** The new brief's advanced diagnosis scenarios are acceptance criteria, not completed functionality. The exact scenario matrix and product-claim limits are recorded in [engineering gap analysis](ENGINEERING-GAP-ANALYSIS.md) and [known limitations](known-limitations.md). Do not present the documentation audit as execution of those tests.

## Round 2 — 2026-11-13/14 (`c642a21` … `aaaa61b`)

Windows 10 host, WSL2 Ubuntu with Docker 29.6, Go 1.27.3, Node 24.22.0. The WSL distro shuts down when no `wsl` session is attached, which restarted Docker and the kind cluster twice before a keep-alive session was used. Metric gaps from those restarts are visible in the early live probes and correctly reported as incomplete evidence.

| Gate | Command | Result |
|---|---|---|
| Go race + coverage (WSL) | `go test -race -covermode=atomic ./cmd/... ./internal/...` with `KUBERIGHT_TEST_DATABASE_URL` set to PostgreSQL 18.7 | All packages pass after fixes; 73.1% aggregate statements. |
| PostgreSQL contract suite (first run ever) | `go test -race -v ./internal/repository/postgres/` | **Found a production defect**: fleet scan heartbeats and completions violated `fleet_scans_failure_details_check` (nil slice stored as JSON `null`), so scans could never finish on PostgreSQL. Fixed in `c642a21`; all store-contract subtests now pass, including new named-lock, nil-list, and policy-precedence contracts. |
| Real-Prometheus attribution replay | `scripts/attribution-replay.sh` with Prometheus 3.15.1 linux-amd64 (SHA-256 verified) | 13/13 pass. The scale-down fixture now keeps removed pods' cAdvisor series after ownership ends; the previous query fails it, the fixed query passes. |
| Dashboard | `npm ci`, typecheck, `eslint . --max-warnings 0`, `vitest run`, `vite build` (in WSL) | Pass; 45 tests. Fixed a committed browser-test mock that exceeded JavaScript's safe-integer range and failed lint. |
| OpenAPI | `scripts/verify-openapi-contract.py`; `openapi-spec-validator 0.7.2` | 49 operations parity; spec valid. |
| Helm | `helm lint --strict`; `helm template` variants; `scripts/render-manifests.sh --check` (Helm 4.3.1) | Pass; manifests current. Automation alerts render only in apply mode; `1h30m` interval renders as 5400 s. |
| Images | `docker build` backend and ML from `git archive` | Backend `kuberight:e2e-*` 13 MB distroless, UID 65532; ML 463 MB. |
| Trivy 0.76.2 (latest) | HIGH/CRITICAL, OS + library | Backend: 0 findings. ML: 0 findings across 23 targets. |

### Live kind cluster

Kubernetes v1.35.1 (kind, 2 nodes, 4 vCPU shared), Prometheus v3.16.0 and kube-state-metrics v2.20.0 from `prometheus-community/prometheus` 29.47.2, OpenCost 1.121.4. KubeRight installed from the chart in `operationMode=apply`, `auth.mode=kubernetes`, `rbac.scope=cluster`, 1-minute recommendation step. Two ServiceAccounts (`alice`, `bob`) were bound to the virtual `kuberight.io` resources.

Workload lifecycle on 2026-11-14 (UTC): `scaledown` ran 6 replicas from 00:09 and was scaled to 2 at 00:26:27; `rollout` moved to a third ReplicaSet at 00:26; StatefulSet pod `web-0` was deleted and recreated with a new UID (`9765da13` → `0408c4a7`); `oversized` requested 1 CPU / 512Mi for ~20m CPU of usage.

| Check (1-hour window ending 01:11) | Result |
|---|---|
| `scaledown` attribution | 6 pods attributed, 4 of them deleted; desired 6 → 2 recorded; CPU and memory replica-time 100%. Flagged incomplete by 4 "unattributable" steps — **a real defect**: cAdvisor's explicitly timestamped series linger for the 5-minute lookback after kube-state-metrics drops a deleted pod. Fixed in `f24e6f9`. |
| `rollout` attribution | 2 ReplicaSet revisions, 4 pods (2 replaced), same lingering-series flag before the fix. |
| `web` StatefulSet | Both `web-0` incarnations kept as separate UIDs plus `web-1`; complete; verdict `recommend`, capped at a 10% reduction for a StatefulSet. |
| `oversized` | Complete; verdict `recommend`; 1000m→800m CPU and 512Mi→410Mi memory (20% per-change cap); P95 19m. |
| Automation loop | alice generated; alice's own approval refused (`separation_of_duties`); bob approved. Plan skipped until the namespace was labeled, then planned 1 change. Run applied it: Deployment generation 1→2 with exactly 800m/1600m CPU and 410Mi/820Mi memory, field manager `kuberight-automation`, annotations with the recommendation ID and previous resources; rollout completed; a second run did not reapply. Audit: create → approve → `automation.apply`. `kuberight_automation_changes_total{action="apply",outcome="applied"} 1`. |
| OpenCost | Allocation API shape confirmed (namespace prices $0.0316/core-hour, $0.00424/GiB-hour; negative allocations for just-started namespaces). The in-cluster deployment showed $0.00 labeled as configured prices — **a real defect** (a failure cached for 15 minutes, no logging, zero cost presented as a price). Fixed in `aaaa61b`. |
| Dashboard on live data | Automation, Savings, and recommendation drawer at 1440×900 and 390×844: 0 px horizontal overflow, 0 console errors. |

## Round 4 — 2026-11-14 (`e581618` … `ed152d8`)

| Gate | Result |
|---|---|
| Go, race, PostgreSQL 18.7 | `go test -race` all packages with the PostgreSQL suite: pass, 73.5% coverage; upgrade from schema 1–4 with data and full down/up round trip pass. |
| ML gate (Python 3.12 image, CI commands) | ruff format/check clean (HEAD was failing), mypy clean, 45 tests, 93.5% coverage. |
| Web | typecheck, lint, 48 vitest; Playwright 46/46 incl. axe on all 20 routes × desktop/mobile (one intermittent failure under full parallel load did not reproduce in 8 repeats). |
| OpenAPI | 50 operations parity; validator OK. |
| Load (fortio in cluster, 3 replicas, PostgreSQL) | Before: 5.1 req/s, p50 4452 ms. After the auth cache: 224 req/s, p50 93 ms, p99 352 ms, 0 errors. Idempotency 1 row from 12 concurrent creates; 8 concurrent automation runs → 1 apply, 7 busy. |
| Live axe audit | 20 views × 2 widths: 0 violations, 0 overflow, 0 console errors (before: 19 views with serious violations, Fleet TypeError). |
| Backup/restore | pg_dump -Fc / pg_restore: 9 tables identical (counts + md5); second release on the restore: identical recommendation and audit hashes; append-only preserved. |
| ML live | Model reused after pod replacement; appended byte → "signature does not match", retrained. |
| OpenShift-like | PSA restricted, UIDs 1000680000/1000680001 GID 0, read-only rootfs, real Route CRD: both pods Ready, API serving, ML wrote signed models. |
| Real traces | Bitbrains fastStorage (GIFT-Eval mirror, SHA-256 verified): 945 VMs, 2,809 folds; KubeRight regressions 1.9% [1.5, 2.4] after the headroom fix (9.1% before); best baseline 18.3%. |
| GitOps live | Gitea 1.24.6: PR #1 opened (201), repeat 200 existing; diff = 4 resource values; comment and second document preserved; mergeable. |
| SSO live | Dex v2.46.1 + oauth2-proxy v7.15.6 sidecar: browser login, HttpOnly/SameSite=Lax cookie, API 200/201 as `oidc:alice@example.com` despite forged `X-Forwarded-*` for mallory/system:masters; 401 without session or with forged headers only. |
| Trivy 0.76.2 | kuberight:e2e-2499080, kuberight-ml:e2e-7df1238, oauth2-proxy v7.15.6: 0 HIGH/CRITICAL. |
| Release rehearsal (local registry) | buildx linux/amd64+arm64 with provenance mode=max and BuildKit SBOMs (index sha256:639cfc1a…); syft 1.55.0 SPDX 2.3 (60 packages); cosign v3.1.4 sign + SPDX attest with a local key; verify and verify-attestation pass; another key rejected. cosign v3 needs `--use-signing-config=false` for offline `--tlog-upload=false`. |

## Round 3 — 2026-11-14 (`3a4bae6` … `f700453`)

| Gate | Result |
|---|---|
| Live post-change verification | `rec_3dfe646d…` (`oversized`, applied by automation at 01:13): `verified`, evidence complete, exact pod-UID attribution, 12000 s post-change window; 0 OOM kills, 0 restarts, 0% throttling, peak memory 0.3% of request (previously printed as "0%"; fixed in `3a4bae6`). |
| PostgreSQL deployment | Chart pre-upgrade migration Job created the schema in PostgreSQL 18; API reports `store: postgres`. |
| Attribution, 5 h window | `scaledown` (6 pods, 4 deleted, desired 6→2), `rollout` (2 revisions), `web` (both `web-0` UIDs): complete; replica-time coverage 97–99%; 0–1 unattributed steps within tolerance. Confirms `f24e6f9` live. |
| Restart gap (defect) | `oversized` returned `insufficient_data`: "CPU and memory sample counts differ". Pods had restarted 6× each during WSL restarts; rate() lacks the first sample after a start. Fixed in `1267589`; API test reproduces the exact live message without the fix. After the fix: 298/298 paired samples, verdict `hold` from the 24 h cooldown after the 01:13 automated change, read from Prometheus resource history. |
| Automation on PostgreSQL | alice generated 4 recommendations; bob approved `scaledown` and `rollout`; the background pass at 04:58:36 applied both (384m and 320m CPU, recommendation-ID annotations). Later `web` (StatefulSet, 250m→225m) applied at 05:18:33. |
| OpenCost | Savings API `priceSource: opencost` (rollout $18.85 → $15.16/month); confirms `aaaa61b` live. |
| Grafana 12.3.1 (chart sidecar ConfigMap) | Dashboard provisioned from `metrics.grafanaDashboard`; 0 panel and 0 page errors at 1600 px dark/light and 390 px. Found two defects: first counter increment invisible to increase() (`cfec4ba`), savings panels empty under honor_labels (`e7ff940`). After the fix `increase(kuberight_automation_changes_total{outcome="applied"}[30m]) ≈ 1.05` for the first change. |
| promtool 3.15.1 | `scripts/verify-monitoring.sh`: 6 alert rules checked and unit-tested (first failure, rollback window, stall after 3 intervals + 10 m, regression, 5xx ratio with low-traffic clamp, unavailable replicas scoped to the release), 18 dashboard queries parsed, no panel overlaps, savings queries pass under both label layouts; the previous dashboard fails the honor_labels case. |
| Go, chart | `go vet`, `go test ./internal/... ./cmd/...` pass; `helm lint --strict`; `render-manifests.sh --check` current. |
| Trivy 0.76.2 | `kuberight:e2e-e7ff940`: 0 HIGH/CRITICAL. |

## Round 1 — 2026-11-05 (`8efcd30` → `2e5fcff`)

| Gate | Command | Result |
|---|---|---|
| Go format, vet, tests (Windows) | `gofmt -l`, `go vet ./...`, `go test` | Pass; 68.3% aggregate statements. The baseline had 4 unformatted repository files. |
| Go race detector (WSL) | `go test -race ./internal/...` | All 15 packages pass; PostgreSQL tests skipped. |
| Historical attribution against real Prometheus | `scripts/attribution-replay.sh` | 13/13 pass. |
| Baseline comparison | Baseline `attribution.go` against the same TSDB | Scale-down reported `complete=true` with a 250m CPU peak (true 1200m); rollout lost an OOM (0, true 1). |
| Dashboard | typecheck, lint, vitest, build | Pass; 42 tests. |
| OpenAPI, Helm, manifests | contract script, validator, lint, `render-manifests.sh --check` | Pass. |
# Clean rerun — 2026-12-13

The current checkout was revalidated locally. `npm ci`, ESLint, TypeScript,
Vitest (22 files / 61 tests), Vite production build, and `npm audit --audit-level=high`
all passed; npm reported zero vulnerabilities. The frontend tests took 393.53 s.
Go `test ./...`, `test -race ./...`, `vet ./...`, and `build ./...` passed.
The OpenAPI validator and repository parity check passed (53 operations, 19
dashboard endpoints, 6 critical schemas). Monitoring verification passed with
3 alert rules, 13 dashboard queries across 17 panels, and the alert/dashboard
unit fixtures. The Prometheus-backed attribution replay passed all 14 scenarios.
Helm strict lint, default/development/production/OpenShift/cluster-wide renders,
and `scripts/render-manifests.sh --check` passed; `git diff --check` was clean.

This rerun did not deploy to a Kubernetes or OpenShift cluster. `oc`, CRC, and
`openshift-install` are unavailable in this environment, so the plain
OpenShift deployment remains unverified. These checks do not close the release
gaps listed in [PRODUCTION-READINESS.md](PRODUCTION-READINESS.md); RC.12 remains
held and production readiness is not established.

## Helm packaging and vulnerability check — 2026-12-13

The `0.1.0-rc.12` chart passed strict Helm lint, default/development/
production/OpenShift/cluster-wide rendering, and deterministic standalone
manifest regeneration. Its package contains the chart README, Apache-2.0
license, values schema, profiles, templates, and Grafana dashboard. The local
production image snapshot was scanned by Trivy 0.76.2 across all severities:
**0 Debian OS vulnerabilities and 0 Go-binary vulnerabilities**. Grype with
`--fail-on negligible` reported no vulnerabilities. The release workflow must
repeat scans against the exact amd64 and arm64 release image before publishing.

Trivy's separate Kubernetes configuration scan flags Docker Hub as an
untrusted registry (KSV-0125); OpenShift intentionally omits fixed UID/GID
fields so its restricted SCC assigns namespace identities. These are
configuration-policy findings, not package vulnerability findings. The chart
has not yet been pushed to OCI or indexed by Artifact Hub. RC.12 remains held;
see [Helm chart publishing](helm-publishing.md) for the signed-release and
repository-registration steps.

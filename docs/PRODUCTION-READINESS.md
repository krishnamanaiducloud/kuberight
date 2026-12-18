# Production readiness

## Current status update - 2026-12-18

RC14 is being prepared locally on `codex/kuberight-rc14-local-release-prep`.
The source metadata targets app `0.1.0-rc.14` and chart `0.1.0-rc.14.1`; it is
not tagged, merged, or published. Per the execution request, no GitHub Actions
workflow is run from this preparation. RC13 remains the latest published
release, and its evidence below must not be attributed to RC14. Production
readiness remains NO-GO until the RC14 trusted release gates and the external
deployment/security/accuracy work below are complete.

PR #42 passed all mandatory hosted quality gates on source commit
`60d1e67d3cbc56c3fda544e7a725c488c7591385` (run `49221283793`). A production
multi-architecture rebuild from that source was pushed as
`docker.io/mohankrishna999/kuberight:0.1.0-rc.13-build.60d1e67`, digest
`sha256:f2ee7ba692df90f622dd38039ec9e9d99760c885a7050f4b270b26a8b7641af0`.
Trivy 0.77.0 (all severities, OS and libraries) and Grype report zero findings
for amd64 and arm64; a fresh Trivy scan of the remote digest also found zero
vulnerabilities on both platforms. SPDX SBOMs and BuildKit provenance/SBOM
attestations were generated. Although the first WSL Docker load attempt timed
out, the pushed digest was subsequently pulled and run on amd64 and arm64;
both `/healthz` and `/readyz` returned HTTP 200. It has no keyless signature.
The chart remains `0.1.0-rc.13.1` and still uses the
previously published `0.1.0-rc.13` image by default. Artifact Hub now confirms
the package listing and `verified_publisher: true`.

The new debug image was not published because Grype found three High and one
Low glibc findings in its pinned BusyBox base on both architectures. The
production scan results do not cover that debug tag. Production approval
remains **NO-GO**: no live OpenShift deployment, external penetration/security
assessment, verified production gateway/access boundary, representative
recommendation accuracy/performance evidence, or keyless signature is available.
The December 13 section below is historical evidence and is superseded where
its release, publication, or Artifact Hub status differs from this update.

## Release candidate update — 2026-12-13

The immutable `v0.1.0-rc.12` release run reached the quality gates but failed
the mobile browser contract test because its `Range` label selected both a
visible combobox and a hidden input. Image/chart publication jobs were skipped;
no RC.12 image or chart was published. Backend, API, Helm/Kubernetes schema,
secret scanning, and dependency vulnerability jobs passed in that run. Image
vulnerability scans did not run because the build-and-scan job was downstream
of the failed mandatory gate, so this is not a clean image-scan result for
RC.12.

RC.12's browser selector issue was corrected in app version `0.1.0-rc.13`;
the chart version is `0.1.0-rc.13.1` so its OCI tag cannot collide with the
production image tag in Docker Hub. Chart templates, profiles and standalone
manifests remain aligned. Local validation passed: Node 26 frontend lint,
type-check, 74 unit tests, production build, zero-finding
`npm audit --audit-level=low`, all 58 desktop/mobile Playwright and
accessibility cases, strict Helm lint, all four profile renders, and manifest
freshness. PR run `49195528066` and the RC.13 release-tag quality gates in run
`49196746700` passed. Hosted amd64 and ARM64 images passed CI Trivy scans and
completed smoke, Kind, and live browser checks.

The exact tagged RC.13 source was built on WSL for production and debug on
amd64 and arm64. Trivy scanned OS and library vulnerabilities at all severities
with zero findings; Grype reported zero matches for all four images. SPDX
SBOMs were generated, and all four image/platform combinations returned HTTP
200 from `/healthz` and `/readyz`. The images are published at Docker Hub:
production digest
`sha256:cd285bf8ce648d07e692dbc737ad06b306e00e80e2a0c5b6db27c43fb428875c`,
debug digest
`sha256:69ea12a4724eac05167af9c3da8320e7ee363869a23d5bbc6f5f9917b99fc3f1`.
These WSL uploads include BuildKit provenance/SBOM attestations; they were not
keyless-signed by the GitHub release workflow.

The release's `Stage, verify, and promote` job failed at Docker Hub login with
`Username and password required` because the `dockerhub-release` environment
does not have `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`. The local WSL scan and
publication subsequently completed as recorded above, but this does not supply
the GitHub keyless release signature or a successful hosted promotion. Chart
`0.1.0-rc.13.1` is published at OCI digest
`sha256:85e08241f3e29bc50cb4a3ac74410626ed3bb00fe97484ea93b397fd2c9a8fff`;
it was pulled back and byte-compared with the package. Production readiness
remains **not established**. The Artifact Hub repository is registered with ID
`5f8a019b-c5aa-480b-b2e9-53756846a757`. Its root-layer metadata artifact was
published and byte-verified at digest
`sha256:a44ba16fa9c46ed1234debf0901d2630a7ad090e2ff1b10f0c693be570454e82`;
Verified Publisher is pending Artifact Hub processing.

**Working-tree validation (2026-12-13; dirty tree based on `3fea6ba`):** Frontend `npm ci`, lint, TypeScript type-check, all 61 unit tests, production build, and `npm audit --audit-level=low` pass (zero findings). Go race tests pass across `./cmd/...` and `./internal/...` with PostgreSQL integration enabled; aggregate statement coverage is 76.4%. `go vet` passes. Strict Helm lint, production/OpenShift profile renders, deterministic standalone manifest generation and `--check` pass. The held `rc.12` chart packages locally with matching chart version fields; the dashboard package and lockfile versions were also aligned, and lint/typecheck/build/npm audit were rerun. The installation and values guides were reconciled with the implementation: no in-app authentication, built-in Go forecasting, no-op inventory resync removed while old values/env are ignored, and private-by-default NetworkPolicy ingress. A fresh disposable Kind v1.37.0 deployment confirmed the default NetworkPolicy has no pod ingress peers and the documented port-forward still returns healthy `/healthz`; a second fresh Kind v1.37.0 deployment with Prometheus, kube-state-metrics, nginx, and a CPU worker exercised live inventory, metric integration, `/readyz`, and a dry-run recommendation. The sample nginx and KubeRight readiness endpoints returned HTTP 200; the sparse-history recommendation regression was fixed and passed the HTTP API race test. Both disposable clusters were deleted afterward. This remains local smoke evidence, not hosted CI evidence or recommendation-accuracy validation.

**Final working-tree revalidation (2026-12-13):** Node 26 lint, type-check, build, audit and all 61 frontend unit tests passed. The 50-case Playwright browser/accessibility suite passed with the workflow's two workers on desktop and mobile; an initial 12-worker run while other suites were saturating the shared host had timeouts/ENOMEM and was rerun under the workflow setting. Go race tests passed with PostgreSQL 18 integration enabled, and `go vet` and the production build passed. `govulncheck` and Python `pip-audit` found no known vulnerabilities; OpenAPI validation and parity passed (53 operations, 19 dashboard endpoints, 6 critical schemas). Helm strict lint and deterministic manifest `--check` passed. Production and debug amd64 images and the production arm64 image built locally; Trivy reported zero HIGH/CRITICAL vulnerabilities and Grype reported none. Syft SPDX SBOMs were generated. Production/debug amd64 and production arm64 images ran read-only as UID 65532 and returned HTTP 200 from `/healthz` and `/readyz`; arm64 used QEMU/binfmt. No artifact was pushed. These are local working-tree checks, not CI on a reviewed commit. Production readiness is still not established: a real OpenShift deployment, reviewed CI run, external security assessment, and verification of gateway/network access restrictions remain open.

The dashboard lazy-loads route pages; the initial JavaScript entry bundle is 383.14 kB (121.48 kB gzip), down from 881.17 kB (261.42 kB gzip) before route splitting. The npm build explicitly suppresses source maps. MUI and TypeScript are pinned to the app-compatible 7.x and 6.x majors; installs and Docker builds do not need `--legacy-peer-deps`. The correlation workload picker now hydrates deep-linked selections from inventory, covered by a regression assertion.

**Production readiness is still not established.** This is local working-tree evidence, not a green CI run on a reviewed commit. A separate ARM64 image built, scanned clean, and passed read-only smoke under QEMU. The local Kind v1.35.8 chart install, API-server dry run, live browser check, and read-only RBAC checks passed; Kubeconform validated 37 resources across the four generated manifests, with two extension resources skipped because their schemas are not included. A Dec 13 attempt to deploy on plain OpenShift could not proceed: the only configured kube context was `kind-aiops-demo`, and `oc`, CRC, and `openshift-install` were unavailable. The `rc.12` OpenShift profile rendered locally, including its Route and ingress-controller NetworkPolicy selector, but was not applied to a cluster. A real OpenShift cluster validation, external penetration test, and production gateway/network access-control verification remain unverified. The app intentionally has no in-app sign-in; production access must be restricted at the gateway/network layer. rc.12 remains HELD, and no images or release artifacts were published. The scorecard below remains the historical 2026-11-20 assessment, not a current score.

## Enterprise acceptance gates — current disposition

The attached production-readiness checklist is evaluated against the exact local candidate and environment. Local PASS results below do not substitute for the hosted workflow or an enterprise deployment.

| Gate | Status | Evidence / outstanding requirement |
|---|---|---|
| Backend build, vet, race tests, PostgreSQL integration | **PASS — local** | Current candidate validation passed; 76.4% aggregate statement coverage. |
| Frontend lint, typecheck, unit tests, production build, browser/accessibility | **PASS — local** | 61 unit tests and 50/50 desktop/mobile browser checks passed. |
| API contract, Helm lint, generated manifests | **PASS — local** | OpenAPI parity 53 operations; strict Helm lint and deterministic render passed; Kubeconform 37 valid / 2 extension schemas skipped. |
| Kind integration and sample applications | **PASS — smoke only** | Disposable Kind sample exercised inventory, Prometheus, readiness, nginx HTTP 200, and guarded dry-run recommendations. Accuracy and scale are not established. |
| Read-only ServiceAccount permissions | **PARTIAL — smoke evidence** | Sample ServiceAccount could list workload data and could not patch Deployments. Verify the full denied-write/Secret/eviction/exec matrix on the reviewed candidate. |
| Production/debug images, vulnerability scan, SBOM | **PASS — local** | amd64 production/debug and arm64 production built and smoke-tested; Trivy zero HIGH/CRITICAL, Grype no findings, SBOMs generated. arm64 execution used QEMU, not native hardware. No artifacts published. |
| Hosted CI on a reviewed commit | **BLOCKED / NOT RUN** | No reviewed candidate workflow run. This is a release gate. |
| OpenShift deployment | **BLOCKED — environment unavailable** | Profile rendered but not deployed; no OpenShift cluster or required CLI tools were available. |
| External security and network boundary | **NOT VERIFIED** | No penetration test or live proof of gateway/TLS policy and bypass-path restrictions. KubeRight has no in-app authentication. |
| Kubernetes recommendation accuracy and performance | **NOT VERIFIED** | Sample smoke is not a representative accuracy study. No candidate benchmark at 10/100/500/1000 workloads or tested service SLO/RPO/RTO exists. |
| Database upgrade/rollback and backup/restore | **PARTIAL** | PostgreSQL integration tests passed; a current-candidate live upgrade/rollback and restore rehearsal was not run in this validation round. |
| Signed/tagged release and published digest verification | **NOT RUN** | `0.1.0-rc.12` failed its hosted release workflow at the mobile browser contract test; publication jobs were skipped, so no image or chart was published. |

### Advanced resource-intelligence acceptance

| Capability | Current disposition | Gate before making the expanded claim |
|---|---|---|
| CPU utilization, quota throttling, pressure, and peak-aware sizing | **IMPLEMENTED, evidence-dependent** | Keep missing cAdvisor/PSI series unavailable; validate exporter labels and severe-throttling/pressure cases without changing existing thresholds absent regression evidence. |
| Replica-aware attribution and busiest-replica protection | **IMPLEMENTED, coverage-gated** | Add/retain tests for uneven replicas, missing replica series, pod UID changes, and rollout boundaries; measure behavior on representative Kubernetes histories. |
| Memory growth safeguard and suspicion indicator | **PARTIAL** | A gated OLS working-set trend reports suspicious growth and evidence, but cannot classify cache warm-up, GC, demand shifts, or a confirmed leak. Synthetic regression cases pass; classifier precision/recall and detection delay remain unvalidated. |
| Predictive OOM risk and time-to-limit | **IMPLEMENTED / NOT VALIDATED** | Assessment now returns a guarded linear limit-crossing estimate and approximate slope-based bounds; no estimate is returned for missing limits, insufficient or incomplete history, non-positive/uncertain growth, restarts, or recent rollouts. Synthetic regression tests and a microbenchmark pass; no held-out Kubernetes trace calibration, prediction interval coverage, or OOM probability is established. |
| OOM cause differentiation | **PARTIAL** | Kubernetes termination/event and node-pressure evidence exists; container-limit vs node OOM vs runtime, cache, native-memory, traffic, or leak causation is not established. Report hypotheses and missing evidence rather than causal conclusions. |
| Runtime intelligence | **PARTIAL** | JVM hints constrain sizing; runtime telemetry for heap, GC, native memory, Node.js, Python, Go, .NET, Kafka, MongoDB, and Redis is not implemented/validated. |
| Explainability/calculation transparency | **PARTIAL** | Structured assessment exposes quantities, safety margins, validation, checks, forecast, and autoscaler/QoS context. Audit exact API-to-UI calculations and add explicitly ranked hypotheses, counterevidence, alternatives, validation steps, and rollback criteria before claiming the full expanded contract. |
| Advanced signal alerts and benchmark evidence | **NOT VERIFIED** | Dedicated leak, time-to-limit, saturation, and replica-imbalance alerts plus deduplication/recovery tests are outstanding. No Kubernetes container-trace accuracy or performance-overhead benchmark has been run for these new diagnoses. |

**Release recommendation: NO-GO for production; conditional continuation for validation.** Do not claim production grade or publish `rc.12` until the blocked and unverified release gates have evidence for the exact reviewed candidate. The full local result ledger is in the current Dec 13 section of [validation evidence](VALIDATION-EVIDENCE.md); this file's older scorecard is historical.

Status on 2026-11-20: **release candidate**, with the evidence below. It reflects branch `feat/standalone-read-only`, which makes KubeRight read-only and one application Deployment with built-in forecasting, and has not yet run in CI. The previous version of this document (2026-11-18) is superseded.

Readiness is scored out of 100. Only evidence from a test or a live run earns points. A row's deduction names exactly what is still missing.

## Scorecard

| Category | Max | Score | Evidence | Still missing |
| --- | ---: | ---: | --- | --- |
| Metric attribution and data correctness | 15 | 14 | Attribution replayed against a real Prometheus in CI. On a live kind cluster, scale-downs, rollouts, and recreated StatefulSet pods were attributed with 97–99% replica-time coverage. Four live-only defects were fixed. | Runs on larger clusters. |
| Optimizer safety and accuracy | 15 | 13 | 945 production VMs, 2,809 week-ahead evaluations, 95% bootstrap intervals: KubeRight regressions 1.9% (1.5–2.4) against 18.3–86.9% for percentile baselines. A memory-headroom defect was found and fixed, and the fix was confirmed on held-out weeks. | Container traces from a Kubernetes cluster. The trace's memory baseline is assumed. |
| Fleet, policy, and verification | 10 | 10 | PostgreSQL contract suite under the race detector. Three replicas: 224 requests/s; idempotent creates across replicas. Live post-change verification `verified` from exact pod-UID evidence. Early checks flag OOM kills, restarts, and severe throttling or pressure within minutes. On kind, a default scan created at startup produced 19 recommendations without anyone queueing it, and the change window (unit-tested). | — |
| Forecasting | 8 | 6 | Built into the API process (no separate service). Model chosen per series by rolling-origin validation against seasonal naive; conformal intervals. On 188 Bitbrains VMs, 90% intervals cover 92.3% (91.0–93.6) for CPU and 92.4% (91.2–93.5) for memory; it beats seasonal naive on 60% (CPU) and 81% (memory) of VMs. Ran in-cluster on kind against real Prometheus, reporting low confidence and no held-out coverage on 7 hours of history. | CPU median WAPE (14.6%) is above seasonal naive (12.9%). No container traces from a Kubernetes cluster. 30- and 90-day horizons have not run against long-retention Prometheus. |
| Security and authorization | 12 | 8 | No sign-in, like Goldilocks (the owner's choice from `0.1.0-rc.8`; `rc.7` had made it the default): every request is served as one anonymous identity, any credentials are ignored, and access depends on port-forward, the NetworkPolicy, and the network. Read-only: the ServiceAccount cannot patch, update, or delete workloads, evict pods, or read Secrets (checked with `kubectl auth can-i` on kind), and it no longer needs TokenReview or SubjectAccessReview. Prometheus bearer tokens only over HTTPS. Gitleaks, govulncheck, and Trivy clean. | Any access control in KubeRight itself: it relies on the network. An external penetration test. |
| Dashboard and accessibility | 8 | 8 | WCAG 2.1 AA audit (axe) on all 20 views at desktop and mobile, live and in CI; a route error boundary. | — |
| Database and operations | 8 | 8 | Upgrade from every earlier schema with data; full down/up round trip; a live `pg_dump`/`pg_restore` identical on every table and served by a second release; Prometheus alerts unit-tested in promtool; Grafana dashboard. | — |
| Kubernetes and OpenShift | 8 | 7 | One application Deployment; live read-only install on kind with recommendations, workload health diagnostics against deliberately broken pods, and in-cluster forecasts. Pod Security `restricted`, arbitrary UIDs with GID 0, read-only root filesystems. OpenShift manifests schema-checked and dry-run against Kubernetes 1.35; OpenShift monitoring discovery unit-tested. One container on OpenShift too, with no proxy sidecar. A separate debug image with a shell. | A run on an OpenShift cluster: monitoring access and the Route have not run there. |
| GitOps and FinOps | 6 | 5 | Pull requests on GitHub and Gitea/Forgejo and merge requests on GitLab, with in-place manifest edits and Helm values edits (live pull request in Gitea; GitHub and GitLab contract-tested); OpenCost per-namespace prices (live). Node impact separates request reduction, feasible node savings, and unmeasured billing. | A live run against github.com or gitlab.com. |
| Tests, documentation, and release | 10 | 8 | [CI run 43940804651](https://github.com/krishnamanaiducloud/kuberight/actions/runs/43940804651) passed every mandatory job on the candidate, including Dependency Review, both architecture image gates, scans, SBOMs, Kind, and the live browser test. A local multi-architecture image was signed, attested, and verified (a wrong key was rejected). | This branch has not run in CI. A tagged keyless-signed release and verification of its published digests. |
| **Total** | **100** | **87** | | |

The live evidence is summarized in the README's [Live validation](../README.md#live-validation) section, and the accuracy method in [Benchmarks](../README.md#benchmarks).

## Open release gates

1. Run the full quality-gates workflow on the reviewed candidate and require a green result.
2. After CI and owner release authorization, publish a new candidate tag only after the failed gate is corrected (RC.12 is immutable and must not be reused) through the release workflow. The chart metadata now matches the workflow's tag check; the workflow builds, scans, keyless-signs the multi-architecture images, and packages/attests the Helm chart.
3. Verify the published Docker Hub digests, image signatures/attestations, chart checksum/signature bundle, and GitHub prerelease. Earlier immutable tags and failed release attempts remain recorded in the [release status](RELEASE-STATUS.md).

## Scope

KubeRight runs in one cluster per installation. It does not ingest cloud billing or keep a FinOps ledger. It never changes workloads: approved recommendations are applied through GitOps pull requests or your own process, then verified, and a regression is reported, not rolled back.

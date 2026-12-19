# Release status

## Current local candidate (2026-12-18)

- App `0.1.0-rc.14`, dashboard package `0.1.0-rc.14`, chart `0.1.0-rc.14.1`.
- Prepared on `codex/kuberight-rc14-local-release-prep`; it is not merged into `main`, tagged, or published. The GitHub Actions workflows were not run, as requested.
- Local WSL2 validation passed Go race tests, frontend lint/typecheck/build and 74 unit tests, 58 desktop/mobile browser tests, strict Helm lint, manifest checks, all-severity amd64/arm64 scans (Trivy 0, Grype 0), both architecture health/readiness smoke tests, and a packaged-chart install plus live browser tests on Kind 1.37 with sample workloads. Exact digests and report inventory are in [validation evidence](VALIDATION-EVIDENCE.md).
- RC13 remains the latest published image/chart and Artifact Hub listing. No RC14 digest, chart publication, GitHub release, keyless signature, or production approval is claimed.
- The release candidate must pass the local WSL build, all-severity scans, packaged-chart deployment and browser checks in the attached validation bundle. Publication requires reviewed source on `main` and the trusted release workflow.
- Existing Verified Publisher registration is retained; repository metadata ID: `5f8a019b-c5aa-480b-b2e9-53756846a757`.

## Current source candidate (2026-12-18)

- App version remains `0.1.0-rc.13`; latest source/release metadata is commit `60d1e67d3cbc56c3fda544e7a725c488c7591385`. PR #42 mandatory CI run `49221283793` passed on that commit. Documentation follow-up was pushed as `10ad9eb`.
- Latest production image rebuild: `docker.io/mohankrishna999/kuberight:0.1.0-rc.13-build.60d1e67`, multi-arch digest `sha256:f2ee7ba692df90f622dd38039ec9e9d99760c885a7050f4b270b26a8b7641af0`. Built from WSL and pushed via ORAS. Trivy 0.77.0 (UNKNOWN through LOW, OS + libraries) and Grype reported zero findings on amd64 and arm64; a fresh Trivy scan of the remote digest also reported zero findings on each platform. SPDX SBOMs and BuildKit provenance/SBOM attestations are included. The pushed image was pulled and run on amd64 and arm64; both `/healthz` and `/readyz` returned HTTP 200. It has no keyless signature.
- The debug image was not rebuilt or published under a new tag: Grype reports three High and one Low glibc findings in the pinned BusyBox base for each architecture. Do not describe the debug tag as vulnerability-free based on the production scan.
- Chart `0.1.0-rc.13.1` remains published at OCI digest `sha256:85e08241f3e29bc50cb4a3ac74410626ed3bb00fe97484ea93b397fd2c9a8fff` and still defaults to app image `0.1.0-rc.13`. Artifact Hub confirms the package is listed with `verified_publisher: true`; latest package security summary reports zero findings.
- Production signoff remains **NO-GO** pending live OpenShift validation, external security assessment, verified gateway/network access boundaries, representative recommendation accuracy/performance evidence, and a keyless-signed release. The historical entries below explain prior release attempts and are not the current state.

- Candidate app version: `0.1.0-rc.13`; chart version: `0.1.0-rc.13.1` (distinct OCI tag to avoid collision with the image).
- Status: PR run `49195528066` and RC13 release-tag quality gates in `49196746700` passed, including frontend, Go, API, Helm, dependency, secret, amd64, and ARM64 checks. The hosted release publish job failed at Docker Hub login because `dockerhub-release` lacks `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`. The tagged source was built on WSL; Trivy (UNKNOWN through LOW) and Grype reported zero vulnerabilities for production and debug images on amd64 and arm64. SPDX SBOMs were generated and all four variants returned healthy `/healthz` and `/readyz`. Both multi-architecture images are published to Docker Hub: production `sha256:cd285bf8ce648d07e692dbc737ad06b306e00e80e2a0c5b6db27c43fb428875c`; debug `sha256:69ea12a4724eac05167af9c3da8320e7ee363869a23d5bbc6f5f9917b99fc3f1`. Chart `0.1.0-rc.13.1` (appVersion `0.1.0-rc.13`) is published at OCI digest `sha256:85e08241f3e29bc50cb4a3ac74410626ed3bb00fe97484ea93b397fd2c9a8fff`; it was pulled back and byte-compared with the WSL package. WSL publication did not produce the hosted keyless signature.
- The immutable `v0.1.0-rc.12` hosted release workflow failed its mobile browser contract test; build, image-scan, and publication jobs were skipped. Do not reuse or move RC.12. RC13 is now the latest published image and chart candidate.
- Artifact Hub repository is registered as `oci://registry-1.docker.io/mohankrishna999/kuberight` with ID `5f8a019b-c5aa-480b-b2e9-53756846a757`. The `artifacthub-repo.yml` metadata artifact is pushed at OCI digest `sha256:a44ba16fa9c46ed1234debf0901d2630a7ad090e2ff1b10f0c693be570454e82` and was pulled back and byte-compared. Verified Publisher remains **PENDING PROCESSING**. See [production readiness](PRODUCTION-READINESS.md), [Helm publishing](helm-publishing.md), and [validation evidence](VALIDATION-EVIDENCE.md).

- Candidate: `0.1.0-rc.11`, published from a local build (below); read-only, one application Deployment, built-in forecasting, no sign-in (like Goldilocks)
- Status: release candidate; see [production readiness](PRODUCTION-READINESS.md) (87/100)
- Previous releases: `0.1.0-rc.10` to `0.1.0-rc.6` (local builds, below) and `v0.1.0-rc.4` (release workflow, 2026-11-19)
- RC.12 is immutable and failed its hosted gate. RC.13 is also immutable and its quality gates passed, but publication stopped before release scans and signing because the Docker Hub environment credentials are missing. Do not move or reuse either tag.

## Published `0.1.0-rc.11` images (2026-11-21)

Built locally with Docker Buildx for linux/amd64 and linux/arm64 from `1c47433`, with SBOM and provenance attestations, and pushed to Docker Hub. The pushed platform digests equal the images that were scanned and tested on kind. No keyless signature (cosign is not installed on the build host), GitHub release, or tag.

| Image | Index digest |
| --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.11` | `sha256:5fa339def0c5bbd15171e06898e703a2016ed62c8cc3125e8dba4a8fe81d5ede` |
| `mohankrishna999/kuberight:0.1.0-rc.11-debug` | `sha256:b2c678422be1e0fafb6252b0f28fd1e09c61fcf83040ca1784d9efb612514a6b` |

What changed: workload metric attribution.

- **The cause of "workload metric attribution is incomplete … attributes none of them to the current workload UID" on OpenShift.** The ownership query required `kube_pod_created` and `kube_replicaset_created` (`kube_job_created` for CronJobs). OpenShift's kube-state-metrics runs with `--metric-denylist=^kube_.+_created$`, so the join was empty for every workload while cAdvisor usage existed. Reproduced with the published `rc.10` image against a kube-state-metrics with OpenShift's exact arguments: `default/netshoot` failed with the reported error. `rc.11` attributes it.
- **How ownership is now established.**
  - `kube_pod_owner` ties each pod UID to its controller.
  - The Kubernetes API ties a ReplicaSet or Job to the workload UID. `kube_replicaset_owner` or `kube_job_owner` covers revisions the API no longer keeps.
  - The pod's creation time (`kube_pod_created`, or `kube_pod_start_time` where `*_created` is not exported) must not predate the workload object, so a deleted same-name workload is never mixed in.
  - No `*_created` family is required, and pod names alone never prove ownership.
- **Diagnostics.** `GET /api/v1/attribution` and the **Metric attribution** panel on a workload page show:
  - the UID chain;
  - every pod identity and why it was attributed, excluded, or not attributed;
  - metric families, coverage, and eligibility.

  Both are read-only and contain no credentials.
- **Outcomes.** The Analyze dialog distinguishes:
  - recommendation created, already right-sized, held, and unsupported;
  - insufficient usage history and missing metrics;
  - incomplete attribution and provider unavailable.

  A workload younger than one step returns `insufficient_history`. A single sample no longer fails with "observation end must be after observation start".
- **Forecasts** use the same UID-attributed history as recommendations. **Rollouts** are dated from API-verified ReplicaSets where `kube_replicaset_created` is absent.
- **Usage charts** accept ranges from 1 minute to 365 days, or a custom start and end. Ranges are queried in UTC and shown in browser time, and a range that predates the available samples says so.
- **No RBAC change.** The ClusterRole and manifests are unchanged apart from the version.

Checks before the push:

- **Regression tests.** The attribution replay runs every scenario against a real Prometheus twice, with upstream and with OpenShift kube-state-metrics series: 18 scenarios per profile, including `netshoot`, a delayed ReplicaSet owner, same-name namespaces, and partial ownership history. On `rc.10` code, 13 of the 14 original OpenShift-profile scenarios failed; the 14th expects a failure. A second regression test pins the single-sample fix.
- **Unit and race tests.** Go race tests pass in 17 packages. The dashboard passes 74 unit tests and 58 browser tests on desktop and mobile.
- **Scans.**
  - Trivy 0.76.2 finds 0 HIGH or CRITICAL in all four platform images, the Go and npm dependencies, and the manifests.
  - gitleaks finds no leaks in the tree or the history.
  - Helm 4.3.1 lint passes, the rendered manifests are current, and they pass a server-side dry run.
- **Release checks.** The favicon, URL-prefix, and Thanos simulation checks from earlier releases still pass on both images.
- **On kind, against both a vanilla and an OpenShift-like monitoring stack, 31 of 31 checks pass for:**
  - single-replica, multi-replica, and rolling-update Deployments;
  - a same-name recreation;
  - StatefulSet, DaemonSet, Job, and CronJob;
  - a restarting container, pod replacement, and missing metrics;
  - a 9.5-minute kube-state-metrics outage;
  - same-name Deployments in two namespaces;
  - CPU throttling and OOM kills.

  Both pods ran 10 minutes with 0 restarts, 0 panics, and 0 query failures.

Rollback: `helm upgrade kuberight charts/kuberight -n <namespace> --reuse-values --set image.tag=0.1.0-rc.10`, or apply the `deploy/manifests/` files from `dd20d9a` (`0.1.0-rc.10`). KubeRight stores no new data in this release, so rolling back needs no migration.

## Published `0.1.0-rc.10` images (2026-11-20)

Built locally with Docker Buildx for linux/amd64 and linux/arm64 from `142fb8c`, with SBOM and provenance attestations, and pushed to Docker Hub. No keyless signature, GitHub release, or tag.

| Image | Index digest |
| --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.10` | `sha256:c74449664ef8d9d866b14a4e04bc040c7290d8a22285ff43ee9e23b2604e24a9` |
| `mohankrishna999/kuberight:0.1.0-rc.10-debug` | `sha256:39a53c7f45c0492fa99e2627db38784dce7e3647794a70ab784041379df240f1` |

What changed: Prometheus and Thanos queries.

- **The cause of the "Prometheus request failed" errors on OpenShift.** A request that got no response lost its cause, so every TLS, DNS, connection, proxy, timeout, token, and cancellation failure looked the same. Two setups failed this way while a direct query worked:
  - `prometheus.url` set by hand to `thanos-querier.openshift-monitoring.svc`, which got neither the ServiceAccount token nor the service CA;
  - an `HTTPS_PROXY` in the pod without `.svc` in `NO_PROXY`, which sent Thanos requests to the proxy.
- **Reproduced against `rc.9`.** Against a simulated Thanos Querier (TLS from a test service CA, bearer token required), the published `rc.9` image reported both setups only as "configured but not responding". `rc.10` connects in both.
- **Fixes.**
  - A configured OpenShift monitoring URL uses the projected ServiceAccount token, re-read as it rotates, and the service CA.
  - `*.svc`, `*.cluster.local`, and loopback hosts bypass the HTTP proxy.
  - Every failure is classified and logged without secrets.
  - Prometheus and forecasting report their real state.
  - `kuberight prometheus-check` diagnoses from inside the pod.
- **Checks before the push.**
  - Go race tests pass in 17 packages, including the new mock-server tests for each HTTP status, TLS, timeout, proxy, token rotation, and log contents.
  - The dashboard passes its unit tests and 52 browser tests.
  - Trivy 0.76.2 finds 0 HIGH or CRITICAL in all four platform images, and the pushed digests equal the scanned images.
  - **Thanos simulation, both images.** With an explicit Thanos URL, a projected-style token and service CA, and a dead `HTTPS_PROXY`, the query succeeds. A wrong token gives `authentication_failed`, another CA gives `tls_error`, and an external host through a dead proxy gives `proxy_error`.
  - **On kind.** `prometheus-check` in the pod: readiness and CPU queries succeed, and all 8 metric families are available. Integrations: Prometheus `connected`, Forecasting `ready`. No usage-query errors after the live browser tests. 0 restarts in 10 minutes.

## Published `0.1.0-rc.9` images (2026-11-20)

Built locally from `b81623b` for linux/amd64 and linux/arm64, with SBOM and provenance attestations.

| Image | Index digest |
| --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.9` | `sha256:485892a3e6821c467aa4828f91b2db08fe50d21c7fa751a322c8a4a155f8c66b` |
| `mohankrishna999/kuberight:0.1.0-rc.9-debug` | `sha256:e0eaaf4d798c41e8c717dace6fbfd409d25613de84ab5de3d37715156445b94e` |

What changed:

- **Branding.** An original KubeRight favicon set and mark, the "KubeRight | Kubernetes Resource Intelligence" title, and the manifest.
- **Static files.** Explicit icon media types and cache headers, and 404 instead of the dashboard page for missing files.
- **`basePath`.** Serves the dashboard under a URL prefix.

Checks before the push:

- Trivy found 0 HIGH or CRITICAL.
- All 8 icon files return 200 with their media types in both images, through a reverse proxy at `/kuberight`, and through the kind Service.
- The live browser tests passed at the root and under the prefix.
- 0 restarts in 10 minutes.

## Published `0.1.0-rc.8` images (2026-11-20)

Built locally with Docker Buildx for linux/amd64 and linux/arm64 from `69997c2`, with SBOM and provenance attestations, and pushed to Docker Hub. Like `rc.6` and `rc.7`, they have no keyless signature and no GitHub release or tag; the next release through the workflow must be `rc.9`.

| Image | Index digest |
| --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.8` | `sha256:e3107f0b3fcf274924c6227e149e122396840da7c8972d53994595f3dcca4cc6` |
| `mohankrishna999/kuberight:0.1.0-rc.8-debug` | `sha256:533616237dda7d8a10348530342d8aebbd57d5bc9e715b5e1f84c454e3296d4d` |

What changed:
- **No sign-in at all.** The authentication modes, the oauth-proxy and oauth2-proxy sidecars, the cookie-secret init container, and the TokenReview and SubjectAccessReview RBAC are removed. Every request is served as `system:anonymous`, and the dashboard has no Connect button or token dialog.
- **Upgrade-safe.** Old `auth`, `approvals`, and `rbac.authReviews` values are accepted and ignored, and old sign-in environment variables are logged as removed.

Checks before the push:
- **Tests:** Go race tests in 17 packages; dashboard typecheck, lint, and 61 unit tests; Helm lint of every profile, CI's checks that unsafe chart values are rejected, kubeconform (37 resources valid, 2 skipped); no breaking `/api/v1` change.
- **Trivy 0.76.2:** all four platform images had 0 HIGH or CRITICAL findings, and the pushed digests equal the scanned images.
- **On kind (Kubernetes 1.35.1),** upgraded with `--reuse-values` from a release that still carried `auth` values, using the pushed amd64 production image:
  - the pod ran one container, with no sign-in settings and no sign-in RBAC rendered;
  - `/api/v1/overview` returned 200 with no credentials, a bogus bearer token, and a Basic header, and never asked for credentials;
  - the live browser test passed without a token, with no Connect button and no "unconfirmed" label;
  - the pod ran 10 minutes through the default scan with 0 restarts and no panic.
- **Layout:** six views at 1440 and 390 px with no horizontal overflow.

## Published `0.1.0-rc.7` images (2026-11-20)

Built locally with Docker Buildx for linux/amd64 and linux/arm64 from `2eb99f7`, with SBOM and provenance attestations, and pushed to Docker Hub. Like `rc.6`, they have no keyless signature and no GitHub release or tag.

| Image | Index digest |
| --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.7` | `sha256:3859773c84ec28633283a875e67ad5e113cb085371d5ca87d1535feadd5ba203` |
| `mohankrishna999/kuberight:0.1.0-rc.7-debug` | `sha256:1a6ceea0d97c26a624eb1b8b3f85660a77da10afa12e811eebabe4bd83c3f389` |

What changed:
- **Authentication disabled by default.** `auth.mode=disabled` is the default in the chart, every profile, and all four manifests, so the dashboard no longer shows the mode as unconfirmed for lack of a token.
- **No sign-in sidecar on OpenShift.** The pod no longer runs oauth-proxy, and the liveness probe reaches the API directly instead of through the proxy.
- **Panics no longer end the process.** A panic in a fleet scan, scheduling tick, or verification pass fails that run, and its stack is logged.
- **Memory headroom.** The Go runtime keeps its heap under 85% of the container memory limit, and the default limit is 1Gi.
- **Probe tolerance.** Probes allow 5 seconds, and liveness restarts the pod only after 2 minutes of failures.

Checks before the push:
- **Trivy 0.76.2:** all four platform images had 0 HIGH or CRITICAL findings, and the pushed digests equal the scanned images.
- **Image contents:** the production image runs as UID 65532 and has no shell.
- **API on kind (Kubernetes 1.35.1),** using the pushed amd64 production image with authentication disabled:
  - API requests without a token, or with a bogus one, got 200;
  - the dashboard showed `recommend mode` with no Connect button and no "unconfirmed" label;
  - the CI live browser test passed.
- **Stability:** the pod ran through the default scan with 0 restarts, and no panic was logged.

## Published `0.1.0-rc.6` images (2026-11-20)

Built locally with Docker Buildx for linux/amd64 and linux/arm64, with SBOM and provenance attestations, and pushed to Docker Hub. They did not go through the release workflow, so they carry no keyless signature and there is no GitHub release or `v0.1.0-rc.6` tag. The workflow refuses to replace an existing version tag.

| Image | Source | Index digest |
| --- | --- | --- |
| `mohankrishna999/kuberight:0.1.0-rc.6` | `5c193ae` | `sha256:7e65c1ffb12a80af2e6fc0e77391a3e463a126121cc08144bd2328a341658399` |
| `mohankrishna999/kuberight:0.1.0-rc.6-debug` | `f80a2a2` (same application code) | `sha256:0d4d48b79b6d0626988604bf7e3b8e46c327c1708d76c90cf30330b4697fbeed` |

Before the push, each platform image was scanned with Trivy 0.76.2 and had 0 HIGH or CRITICAL findings. The production image runs as UID 65532 and has no shell. The amd64 production image, at the same digest that was pushed, ran on kind (Kubernetes 1.35.1) with Kubernetes authentication:

- unauthenticated API requests got 401;
- every Prometheus metric family was available;
- the Overview health counts matched kubectl (30 pods);
- the CI live browser test passed.

CI on `main` at `f80a2a2` passed every gate except that live browser test, which still expected the Overview at `/`. `5c193ae` fixes the test.

## CI on the candidate pull request

[Run 43940804651](https://github.com/krishnamanaiducloud/kuberight/actions/runs/43940804651) on `914a498` (2026-11-16) passed every mandatory job:

- Go (race tests with PostgreSQL and the attribution replay)
- Dependency vulnerabilities
- Python
- Frontend
- Helm and Kubernetes schemas
- Secret scanning
- Build, scan, SBOM, smoke, and Kind (including the live browser accessibility test)
- ARM64 build, scan, and execution
- Dependency Review
- The aggregate `All mandatory gates passed` job

The Dependency graph is enabled and Dependency Review passed. The final source commit `fa1caf4` passed every mandatory pull-request gate in [run 44361712715](https://github.com/krishnamanaiducloud/kuberight/actions/runs/44361712715) and was merged as `c85ebb4`.

The immutable `v0.1.0-rc.3` tag is retained as a failed release attempt. Its release workflow stopped at startup before any job or publication because the reusable quality-gate workflow requested `pull-requests: read` while the release caller granted only `contents: read`. The `rc.4` candidate grants the caller the same read permission; no `rc.3` Docker image or GitHub release was published.

The immutable `v0.1.0-rc.5` tag is also retained as a failed release attempt. Its quality gates failed at "Verify committed standalone manifests": the manifests had been rendered with Helm 3, which omits the blank line Helm 4.3.1 writes after each document separator. The publish job never ran, so no `rc.5` Docker image or GitHub release exists. `rc.6` carries manifests rendered with Helm 4.3.1, the version CI uses.

## Local reproduction of the required gates (2026-11-15)

| Gate | Result |
| --- | --- |
| Go formatting, vet, race tests with PostgreSQL 18.7 (schema version 7) | Pass on `223a8df` (2026-11-16), 17 packages; statement coverage last measured at 75.3% on `141f0cc` (floor 45%) |
| In-place resize on kind (Kubernetes 1.35.1), run by hand | Staged resize, halt and rollback, and rollback after a regressed verification at `838522c`; migration 7 through the Helm hook at `538c6f4`; not rerun on later commits |
| Attribution replay against Prometheus | 13/13 |
| Python ruff, mypy, pytest | Pass; 50 tests, 94.1% coverage (floor 90%) |
| Dashboard lint, types, unit tests, build | Pass; 56 tests |
| Browser contract and accessibility tests | 48/48, axe on all 20 views at two widths |
| OpenAPI contract | 52 operations in parity; spec valid; `scripts/check-openapi-compat.py` finds no breaking `/api/v1` change since `7822425` |
| Helm lint, profiles, unsafe-value rejection, standalone manifests | Pass |
| Alert rules and dashboard queries in promtool | Pass |
| govulncheck | No vulnerabilities (after moving to Go 1.27.4 for GO-2026-6859) |
| pip-audit | No known vulnerabilities |
| npm audit (high) | Pass; nine moderate advisories in lint-only development dependencies |
| Gitleaks over the full history | No leaks |
| Trivy (HIGH/CRITICAL) on backend, ML, and oauth2-proxy images (rc.4; the ML image no longer exists) | 0 findings |
| Multi-architecture build, SBOM, cosign sign/attest/verify (local registry) | Pass |

## Local evidence on `feat/standalone-read-only` (2026-11-19)

| Gate | Result |
| --- | --- |
| Go formatting, vet, race tests with PostgreSQL 18.7 (schema version 8) | Pass, 16 packages |
| Dashboard typecheck, lint, unit tests | Pass; 62 tests |
| Playwright end-to-end (desktop and mobile Chromium, WCAG 2.1 AA audit of every view) | Pass; 50 tests |
| OpenAPI | Valid; 53 operations in parity; no breaking `/api/v1` change since `v0.1.0-rc.4` |
| Helm lint (every profile), standalone manifests rendered with Helm 4.3.1, kubeconform | Pass; 45 resources valid, 2 skipped (Route, ServiceMonitor) |
| Alert rules and dashboard queries in promtool | Pass |
| Forecast backtest on 188 Bitbrains VMs | 90% intervals cover 92.3% (CPU) and 92.4% (memory) |
| Live read-only install on kind (Kubernetes 1.35.1) | One Deployment; write permissions absent; default scan produced 19 recommendations; diagnostics reported an OOM kill, an image pull error, an unschedulable pod, and repeated restarts; in-cluster forecasts |
| OpenShift | Not tested on OpenShift |

## Pending repository evidence

- An all-green quality-gates run on `main` at `5c193ae` or later.
- A release through the release workflow (`0.1.0-rc.11` or later, since `rc.6` to `rc.10` already exist on Docker Hub): keyless signatures and attestations on the published digests.
- The packaged Helm chart, checksum, and Sigstore bundle attached to the GitHub prerelease.

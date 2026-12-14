# Release status

## Current held source candidate (2026-12-13)

- Candidate: `0.1.0-rc.12`. The chart `version`/`appVersion` and private dashboard package/lockfile versions now match the release candidate.
- Status: HELD. This working tree has not passed hosted CI; no `rc.12` image, signed release, or packaged chart has been published.
- Source baseline: commit `9c9823629b708667517c5edb9d7435cca811b8f7` on branch `codex/kuberight-rc12-readiness-20261213`. Later documentation-only acceptance updates do not change the candidate image or release status.
- Docker Hub currently lists `0.1.0-rc.11` and `0.1.0-rc.11-debug` as the latest production/debug tags. Their digests are `sha256:5fa339def0c5bbd15171e06898e703a2016ed62c8cc3125e8dba4a8fe81d5ede` and `sha256:b2c678422be1e0fafb6252b0f28fd1e09c61fcf83040ca1784d9efb612514a6b`, respectively. [Docker Hub tags](https://hub.docker.com/r/mohankrishna999/kuberight/tags)
- The GitHub tags endpoint currently lists source tags only through `v0.1.0-rc.5`, and the Releases endpoint is empty. [GitHub tags](https://github.com/krishnamanaiducloud/kuberight/tags) · [GitHub releases](https://github.com/krishnamanaiducloud/kuberight/releases)
- The release workflow rejects a tag unless it matches both chart version fields. The source chart was `0.1.0-rc.8`; it now targets the already-held `0.1.0-rc.12` source candidate. No chart package history is available in GitHub Releases to establish a separately published chart successor.
- Production readiness remains NOT ESTABLISHED; see [production readiness](PRODUCTION-READINESS.md). No publication was performed.

The current release recommendation is **NO-GO for production**. Required open evidence includes reviewed hosted CI, live OpenShift deployment, external security assessment and network-boundary verification, representative Kubernetes accuracy/performance results, current-candidate database upgrade/rollback/restore rehearsal, and signing/attestation verification for published artifacts. The latest acceptance matrix is in [production readiness](PRODUCTION-READINESS.md); dated local command results are in [validation evidence](VALIDATION-EVIDENCE.md). Do not treat local builds, scans, or profile rendering as release publication evidence.

## Historical `0.1.0-rc.8` image release (2026-11-20)

`rc.8` was published from a local build (details below); it was read-only, one application Deployment, built-in forecasting, and no sign-in (like Goldilocks). At that time, the next release workflow version was expected to be `rc.9`; the Docker image stream has since progressed through `rc.11`. Historical notes below do not describe the current candidate.

Built locally with Docker Buildx for linux/amd64 and linux/arm64 from `69997c2`, with SBOM and provenance attestations, and pushed to Docker Hub. Like `rc.6` and `rc.7`, the `rc.8` images have no keyless signature and no GitHub release or tag.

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

- An all-green quality-gates run on `main` for the held `v0.1.0-rc.12` candidate.
- A successful `v0.1.0-rc.12` release workflow, including keyless signatures and attestations for the published production/debug digests.
- The packaged `kuberight-0.1.0-rc.12.tgz`, checksum, and Sigstore bundle attached to the GitHub prerelease and independently verified.

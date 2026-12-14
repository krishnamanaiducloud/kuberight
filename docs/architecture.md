# Architecture

**Last reviewed:** 2026-12-11

KubeRight is a read-only Kubernetes resource optimization service. One Go process serves the HTTP API, recommendation and forecast engines, diagnostics, and the React dashboard. It reads the local Kubernetes API and Prometheus; PostgreSQL, OpenCost, Git providers, and webhooks are optional external integrations.

```mermaid
flowchart LR
  Browser[Operator browser] -->|same-origin HTTP| App[Go API and embedded React dashboard]
  App -->|read-only list/get| K8s[Local Kubernetes API]
  App -->|PromQL| Prom[Prometheus]
  App -->|durable state when configured| DB[(PostgreSQL)]
  App -->|namespace pricing when configured| Cost[OpenCost]
  App -->|approved patch proposal| Git[GitHub, GitLab, Gitea or Forgejo]
  App -->|lifecycle events| Hook[Configured webhook]
```

## Go service

`cmd/kuberight` starts one HTTP server. It serves the dashboard and the versioned `/api/v1` contract from the same origin. The service uses bounded request bodies and timeouts, request IDs, structured logs, panic recovery, security headers, Prometheus instrumentation, and health/readiness endpoints.

The Kubernetes integration is read-only. The chart grants `get` and `list` for the resources KubeRight observes; it does not grant workload mutation. Recommendation generation is deterministic and uses Prometheus evidence, workload history, data-quality gates, and risk controls. Approval records a human decision. KubeRight does not apply approved resources; it can export a patch or propose a Git change for review.

Prometheus queries are bounded by lookback, resolution, response size, timeouts, and in-flight limits. Missing or unavailable data is represented as unavailable or insufficient, not as zero. Prometheus enriches recommendation, history, fleet efficiency, correlation, hotspot, and forecast views; its outage is surfaced to operators.

## Persistence and audit

With `KUBERIGHT_DATABASE_URL`, PostgreSQL stores recommendations, reviews, policies, fleet scans, verification outcomes, webhook outbox records, and audit events. Checksummed migrations run transactionally under an advisory lock. The Helm chart runs a bounded migration Job; serving pods verify the expected schema without running DDL. Database audit triggers reject application-level update, delete, and truncate operations, but PostgreSQL administrators remain trusted operators.

Without PostgreSQL, a bounded in-process store is used. Its records are lost on restart and are not shared across replicas. The chart rejects multi-replica serving without the database configuration required for shared state.

## Dashboard

The React and TypeScript dashboard is bundled into the Go image and served as a same-origin single-page application. It has no built-in sign-in; access must be restricted by the network or an authenticating gateway. The UI reports unavailable integrations explicitly and does not substitute demo data.

Routes load their page code on demand. The production build disables source-map output. The dashboard supports workload inventory, history, recommendation evidence, approvals, policy and fleet controls, forecasting, GitOps proposals, and operational views described in the [README](../README.md).

## Forecasting and recommendations

Forecasting runs in the Go process. Models are selected from deterministic candidates using rolling-origin validation against a seasonal-naive baseline; results include accuracy and prediction intervals when history supports validation. Forecasts are advisory and cannot authorize a Kubernetes change.

Recommendations combine usage statistics with safeguards for sparse or stale history, rollouts, restarts, OOM kills, throttling, saturation signals, autoscaler interaction, workload trends, and configured policy. Each generated recommendation carries data-quality, confidence, risk, and assessment details. Approval rechecks freshness and workload identity for Prometheus-generated recommendations.

## Deployment and trust boundaries

The Helm chart deploys the Go application, ServiceAccount and RBAC, Service, health probes, disruption budget, and optional network, ingress/Route, and monitoring resources. It does not install Kubernetes metrics, Prometheus, PostgreSQL, or OpenCost. Production-shaped values require operators to provide and secure those services, credentials, network paths, and TLS termination.

The production image is non-root and distroless. The separately built debug image includes a shell and is for troubleshooting only. The OpenShift profile is not certified by a run on an OpenShift cluster; see [known limitations](known-limitations.md).

KubeRight has no in-app identity or authorization boundary. Anyone who can reach its API can view data and record approvals or rejections. Restrict access to a port-forward or a trusted ingress/gateway, and do not expose `/healthz`, `/readyz`, or `/metrics` publicly.

## Deliberate boundaries

- One installation reads one cluster; there is no remote-cluster registration or federation.
- KubeRight never mutates production workloads. Humans apply reviewed GitOps changes.
- Savings estimates are not billing or realized savings; full cloud-billing ingestion is out of scope.
- Node impact is a requests-based packing estimate, not an exact scheduler or autoscaler simulation.
- PostgreSQL is external. Availability SLOs, failover objectives, external penetration testing, and OpenShift cluster acceptance remain unverified.

See [known limitations](known-limitations.md) and [production readiness](PRODUCTION-READINESS.md) for the current evidence and open gates.

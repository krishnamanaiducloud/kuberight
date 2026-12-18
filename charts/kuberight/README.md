# KubeRight Helm chart

KubeRight inspects Kubernetes workloads and presents explainable resource
recommendations. Its ServiceAccount is read-only: it does not patch or restart
workloads. Applying an approved recommendation remains an operator or GitOps
action.

> **Release status:** the current source candidate is chart `0.1.0-rc.14.1` for app `0.1.0-rc.14`. It is not published. RC13 remains the latest published chart/image; the verified publisher identity belongs to the existing Artifact Hub repository. RC14 must pass the trusted release workflow before being described as published or signed.
>
> Historical RC13 status: Chart `0.1.0-rc.13.1` packages app `0.1.0-rc.13`.
> A production multi-architecture rebuild from source commit `60d1e67` is also
> published as `0.1.0-rc.13-build.60d1e67` with digest
> `sha256:f2ee7ba692df90f622dd38039ec9e9d99760c885a7050f4b270b26a8b7641af0`.
> Trivy and Grype report zero vulnerabilities for amd64 and arm64; BuildKit
> provenance and SBOM attestations are attached. The pushed digest was pulled
> and both platforms returned HTTP 200 from `/healthz` and `/readyz`; a fresh
> all-severity Trivy scan of the remote image found zero vulnerabilities. The
> chart continues to use the published `0.1.0-rc.13` image by default. The debug image
> was not rebuilt: current Grype data reports four findings in its BusyBox base.
> Artifact Hub lists this repository as a Verified Publisher. Keyless release
> signing has not completed.
> Production readiness remains **not established**. Review the
> [production readiness report](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/PRODUCTION-READINESS.md)
> and [known limitations](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/known-limitations.md)
> before evaluation. This chart release does not mean production certification.

## Prerequisites

- Kubernetes **1.35 or newer**. OpenShift is supported through the supplied
  profile; verify the cluster version and policy before installing.
- Helm **3.8 or newer** for OCI chart support and `kubectl` configured for the
  target cluster. The deploying identity needs permission to create the
  resources rendered by the selected profile. Cluster-wide inventory requires
  cluster-scoped RBAC permission.
- Linux worker capacity for the configured KubeRight pod. The default image is
  published for `linux/amd64` and `linux/arm64`; the chart schedules Linux pods.
- For recommendations, a Prometheus-compatible endpoint with cAdvisor
  container CPU and memory metrics. kube-state-metrics is recommended for
  restart and OOM history. Without usable metrics, recommendations may be held
  or show unavailable evidence rather than treating missing data as zero.
- For multiple API replicas or autoscaling, an external PostgreSQL database,
  a pre-created connection Secret, and persistent database backups. The chart
  does not deploy PostgreSQL or Prometheus.
- A trusted access path. KubeRight has **no sign-in**. Anyone who can reach the
  Service, Route, or Ingress can view cluster inventory and review
  recommendations. Keep the default ClusterIP private or restrict external
  access at the network / identity gateway. `/metrics` is also unauthenticated.

## Install from Artifact Hub / OCI

Artifact Hub is a catalog; the OCI package and application image are pulled
from Docker Hub. The repository is `oci://registry-1.docker.io/mohankrishna999/kuberight`.

```sh
helm registry login registry-1.docker.io -u <dockerhub-username>

helm upgrade --install kuberight \
  oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 \
  --namespace kuberight --create-namespace
```

This installs one API replica in `recommend` mode, with namespace-scoped
read-only inventory, a ClusterIP Service, probes, a restrictive pod security
context, a default-deny pod ingress NetworkPolicy, and no external route. The
chart does not install Prometheus Operator CRDs. Set only documented values;
the chart validates unknown and unsafe values with its schema.

Open the dashboard locally:

```sh
kubectl -n kuberight port-forward svc/kuberight 8080:8080
```

Then browse to <http://127.0.0.1:8080>. Check the rollout and readiness:

```sh
kubectl -n kuberight rollout status deployment/kuberight --timeout=180s
kubectl -n kuberight get pods,services,networkpolicies
curl --fail http://127.0.0.1:8080/healthz
curl --fail http://127.0.0.1:8080/readyz
```

For repeatable or production-shaped installs, pin the image digest, review the
rendered RBAC and NetworkPolicy, and set explicit ingress / gateway policy,
TLS, monitoring labels, resource limits, and capacity settings. Do not expose
the dashboard publicly without an external authentication and network control.

## Operating profiles

Profiles are overlays in `profiles/`; each can be reviewed locally with
`helm template`. They are starting points and need environment-specific
configuration.

| Profile | Use | Extra requirements |
| --- | --- | --- |
| `profiles/development.yaml` | Local or test cluster | Use test data and a restricted namespace. |
| `profiles/production.yaml` | HA-shaped baseline | Create external PostgreSQL Secret `kuberight-database` with a `url` key before installation; configure a separate migration Secret where possible, backups, TLS, alerting, topology, and network policy. |
| `profiles/openshift.yaml` | OpenShift Route and platform monitoring | Use a namespace with the restricted SCC; review Route host, trusted ingress path, monitoring role, and policy selectors. The profile does not grant a custom SCC. |
| `profiles/cluster-wide.yaml` | Fleet-wide inventory overlay | Grants cluster-scoped read-only workload inventory; use only when authorized. Combine with the desired platform profile. |

Examples:

```sh
helm pull oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 --untar

# OpenShift: review the Route and configure namespace/network access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 -n kuberight --create-namespace \
  -f kuberight/profiles/openshift.yaml

# Fleet-wide inventory: intentionally requests cluster-scoped read access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 -n kuberight --create-namespace \
  -f kuberight/profiles/cluster-wide.yaml
```

The production profile requires external PostgreSQL. Create its Secret without
placing credentials in shell history or source control. For example, provision
it through your secret manager or a sealed/external-secrets controller:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: kuberight-database
  namespace: kuberight
type: Opaque
stringData:
  url: postgres://kuberight:<password>@postgres.example.net:5432/kuberight?sslmode=verify-full
```

The migration hook applies checksummed migrations before the serving rollout.
Use a dedicated, short-lived DDL connection through
`database.migrationJob.existingSecret`; keep `database.existingSecret` limited
to the permissions needed by the application. Database backup, restore, and
upgrade compatibility are the operator's responsibility.

## Configuration and integrations

View defaults and the complete schema:

```sh
helm show values oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1
helm show chart oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1
```

Important values:

| Value | Default | Notes |
| --- | --- | --- |
| `operationMode` | `recommend` | `observe` or `recommend`; both modes are read-only. |
| `rbac.scope` | `namespace` | Use `cluster` only for fleet-wide inventory. Review rendered roles. |
| `prometheus.url` | `""` | Existing Prometheus-compatible query endpoint. HTTPS is preferred; configure the bearer-token file and CA values for protected endpoints. |
| `prometheus.discovery` | `true` | Uses supported in-cluster monitoring discovery where available; otherwise configure `prometheus.url`. |
| `database.enabled` | `false` | Required for more than one replica or autoscaling, durable shared state, and durable webhook outbox. |
| `defaultScanInterval` | `6h` | Creates an initial scan schedule; set `0s` to disable auto-creation. |
| `ingress.enabled` / `route.enabled` | `false` | Leave disabled unless an authenticated, access-restricted path is configured. |
| `metrics.serviceMonitor.enabled` | `false` | Requires Prometheus Operator CRDs. |
| `metrics.prometheusRule.enabled` | `false` | Requires Prometheus Operator CRDs and compatible rule handling. |

See the [values reference](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/helm-values.md)
for the full values contract and [operations runbook](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/operations-runbook.md)
for monitoring, upgrades, rollback, backup, and incident procedures.

## Upgrade and uninstall

Set an explicit version on every upgrade and preserve the values used by the
release. Review the rendered changes before applying them:

```sh
helm template kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 -n kuberight -f values.yaml
helm upgrade kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.13.1 -n kuberight -f values.yaml --wait --timeout 5m
```

Helm rollback does not reverse database migrations. Confirm the target binary
supports the current schema and use the documented backup / restore procedure
before changing a stateful deployment. Uninstalling removes chart-managed
Kubernetes resources; it does not delete external PostgreSQL data or
operator-managed Secrets.

## Validation and support

The source repository contains the chart validation and rendered manifests.
Run `helm lint --strict charts/kuberight`, render each selected profile, and
check `scripts/render-manifests.sh --check` before changing chart defaults.
Review the [validation evidence](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/VALIDATION-EVIDENCE.md)
and [release status](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/RELEASE-STATUS.md).

KubeRight does not claim a calibrated memory leak classifier, guaranteed
time-to-OOM prediction, or complete causal OOM diagnosis. Missing telemetry is
shown as unavailable. Review the [known limitations](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/known-limitations.md)
before enabling recommendations.

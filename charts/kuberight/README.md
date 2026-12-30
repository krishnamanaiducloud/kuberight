# KubeRight Helm chart

Starting with 0.1.0-rc.17 the runtime image uses `docker.io/mohankrishna999/kuberight-runtime`. The Helm chart remains at `oci://registry-1.docker.io/mohankrishna999/kuberight`. Use the new image repository when overriding chart values.

KubeRight inspects Kubernetes workloads and presents explainable resource
recommendations. Its ServiceAccount is read-only: it does not patch or restart
workloads. Applying an approved recommendation remains an operator or GitOps
action.

> [Artifact Hub](https://artifacthub.io/packages/helm/kuberight/kuberight)
> package target is chart `0.1.0-rc.17.1` for image `0.1.0-rc.17`. Use the full chart
> version in every Helm command. Production approval remains open. Review the
> [production readiness report](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/PRODUCTION-READINESS.md)
> and [known limitations](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/known-limitations.md)
> before evaluation. This chart release does not mean production certification.

## Candidate versions

This source packages chart `0.1.0-rc.17.1` for app `0.1.0-rc.17`.
For local validation, load the candidate image into the isolated cluster and
override `image.repository` and `image.digest` with the verified image.
Do not use the older public image to evaluate the candidate chart.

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
helm upgrade --install kuberight \
  oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.17.1 \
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
  --version 0.1.0-rc.17.1 --untar

# OpenShift: review the Route and configure namespace/network access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.17.1 -n kuberight --create-namespace \
  -f kuberight/profiles/openshift.yaml

# Fleet-wide inventory: intentionally requests cluster-scoped read access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.17.1 -n kuberight --create-namespace \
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
  --version 0.1.0-rc.17.1
helm show chart oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.17.1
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
  --version 0.1.0-rc.17.1 -n kuberight -f values.yaml
helm upgrade kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.17.1 -n kuberight -f values.yaml --wait --timeout 5m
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

## Signature verification

For releases signed with the [Cosign release key](https://raw.githubusercontent.com/krishnamanaiducloud/kuberight/main/cosign.pub), check the SHA-256 fingerprint of the DER public key against `artifacthub.io/signKey` and a trusted copy. Verify the immutable chart manifest digest using `cosign verify --key cosign.pub --new-bundle-format=false registry-1.docker.io/mohankrishna999/kuberight@sha256:<digest>`. The Signed badge depends on registry evidence for each version.

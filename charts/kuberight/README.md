# KubeRight Helm chart

Starting with 0.1.0-rc.17 the runtime image uses `docker.io/mohankrishna999/kuberight-runtime`. The Helm chart remains at `oci://registry-1.docker.io/mohankrishna999/kuberight`. Use the new image repository when overriding chart values.

KubeRight inspects Kubernetes workloads and presents explainable resource
recommendations. Its ServiceAccount is read-only: it does not patch or restart
workloads. Applying an approved recommendation remains an operator or GitOps
action.


## Reading pressure and forecast evidence in 0.1.0-rc.20.1

In Forecasting, choose memory and a 3, 10, 30 or 60 minute horizon with one-minute steps. Compare the predicted direction with recent working set. A rising line is a reason to investigate. Check the held-out error and the sample counts before acting.

A gap longer than three slots resets the usable history. The retained window needs at least 48 measured slots, 80% coverage and at least as many observations as forecast steps. A stale last reading or too little evidence can prevent a forecast. Short gaps retain their elapsed time. Only measured targets count toward model selection. Incomplete or irregular data caps confidence at 30% and cannot justify a capacity change. The confidence score measures evidence quality. It does not give the probability of a correct prediction.

**After an OOM kill**, treat displayed sizes as estimates. A failed allocation may exceed every sampled peak. A confirmed kill blocks approval even when coverage is otherwise sufficient. Review allocation failures and memory usage under representative load, then collect a clean window before approving a change. Incomplete data still blocks approval.

Check the selected window and last sample times before using a percentile. CPU is the busiest matching replica's rate over at least two minutes. Working set uses the highest sample in the step. Short peaks can fall between scrapes. A 15-second chart and a one-minute recommendation can therefore differ. For Prometheus scraping every 15 seconds, a one-minute recommendation step keeps several observations per bucket. Short lookbacks are useful for diagnosis. Do not reduce requests until the coverage checks pass.

The demand panel shows the peak share of throttled CFS periods and highlights a working set that reached 85% of the current memory limit. This is a review threshold. Only a timestamped OOM termination proves a kill on the timeline. KubeRight reports a missing series as unavailable. Jobs use their terminal conditions for health. A completed Job can have zero active pods. Job cost at continuous utilization is a scenario. Actual cost depends on duration and run frequency.

For a CPU utilization HPA, compare the active controller reading with both request totals. Changing one request changes the denominator. The estimate keeps demand fixed and applies both replica bounds. It cannot predict stabilization delays, pending pods or additional metrics. Check the actual HPA and its events before a rollout. All scenarios are advisory.


## Review a multi-container workload

Open **Workloads**, choose a namespace and select a controller. The filters distinguish multiple containers, init-driven scheduling and Kubernetes native sidecars. Expand **Reserved capacity** for totals over every matching page in the authorized scope. Jobs have no continuous reservation in that breakdown.

1. Select a container name. Compare its request, limit, usage distribution, startup peaks and throttling. Inspect the attribution window before generating a recommendation. A missing series is unknown. Short init processes can finish between scrapes.
2. Read **Scheduling request** and **Reserved capacity**. For example, an app and idle helper totaling 270m plus a 50m native sidecar run at 320m. A preceding 900m init sets the CPU scheduling request. A later 256 MiB migration overlapping the 32 MiB sidecar sets a 288 MiB memory floor. With two replicas, the example reserves 1.8 cores and 576 MiB. At USD 0.045 per CPU-hour, USD 0.006 per GiB-hour and 720 hours it costs an estimated USD 60.75. Reducing app CPU alone would leave that CPU reservation unchanged.
3. Expand **What if** to change one container, headroom, rates and replicas. Review QoS, HPA, quotas and node fit before exporting a reviewed patch. Use **Forecast** for a container, the workload envelope or the observed namespace. Daily horizons require long, contiguous history. Prediction intervals describe uncertainty.
4. Check admitted replicas for injected containers, debug sessions and temporary startup boosts. Confirm resource changes against the source template and use the rollback values if health deteriorates.

The default `--set operationMode=recommend` permits role-authorized review records and file downloads. It blocks Git writes even with configured credentials. For an explicit Git pull request use `--set operationMode=approval`, protected administrator access and a configured Git provider. Demo access cannot create pull requests. Use `observe` for inventory without recommendation generation. The chart rejects mutation mode. Kubernetes resize discovery is informational. No cluster apply or resize permission is granted.

## Choose an installation

KubeRight compares Kubernetes requests with Prometheus usage. It forecasts resource demand and estimates how a change may affect monthly cost. Workload changes stay in your deployment process. A recorded approval alone changes no workload.

The chart, appVersion and Linux amd64 production image use `0.1.0-rc.20.1`. Use Kubernetes 1.35 or newer, Helm 3.8+ or Helm 4, and an existing Prometheus with cAdvisor and kube-state-metrics for historical evidence. Confirm the target with `kubectl config current-context`. The default ServiceAccount reads only its namespace. Cluster-wide visibility requires permission to install the chart's read-only ClusterRole and binding.

### Start with a single replica

```sh
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1 -n kuberight --create-namespace --wait --timeout 5m
kubectl -n kuberight port-forward svc/kuberight 8080:8080
```

Open [Overview](http://localhost:8080/overview), [Workloads](http://localhost:8080/workloads) or [Savings](http://localhost:8080/savings). This private evaluation mode allows anonymous reads. Its memory store is temporary. Supply the Prometheus URL for your own cluster. Missing samples or unset prices limit the report.

### Select platform and replica profiles

```sh
helm pull oci://registry-1.docker.io/mohankrishna999/kuberight --version 0.1.0-rc.20.1 --untar
bash kuberight/profiles/install.sh --list
bash kuberight/profiles/install.sh right playground --profile kind --profile single --profile demo --render
```

Replace `kind` with `kubernetes`, `minikube`, `k3s`, `openshift`, `rancher`, `eks`, `aks` or `gke`. These overlays select portable defaults. OpenShift leaves UID and group assignment to the platform. K9s is a client. Select the profile for its underlying cluster. Only Kind has live evidence for this release. Inspect the render before omitting `--render`. A final `-f site.yaml` wins over the profiles.

| Profile | Use |
|---|---|
| `single` | One replica. Add `external-postgres` for durable data. |
| `multi` | Two replicas, spread across two or more workers, a disruption budget and external PostgreSQL. |
| `protected` | Sign-in, TOTP where provisioned, optional OIDC, TLS and durable sessions. Combine with single or multi. |
| `demo` | Anonymous reviews and example USD rates on a private ClusterIP. Only use an isolated evaluation namespace. No synthetic data is injected automatically. |
| `sample-rates` | Illustrative USD inputs only. Replace them with your contract rates. |

### Install with your own PostgreSQL and sign-in

Create the namespace first. Project these Secrets through your secure provisioner. Never store the values in Helm files, command arguments, launchers or source control.

| Secret | Keys and purpose |
|---|---|
| `external-postgres` | `url` holds a PostgreSQL URL for an existing database. Use verify-full and the server CA. |
| `kuberight-tls` | `tls.crt` and `tls.key` for the browser-visible DNS name. |
| `kuberight-users` | `config.json` with managed identities. See the [identity guide](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/identity.md). |

A dedicated migration Secret can be selected with `database.migrationJob.existingSecret`. The chart never installs or manages PostgreSQL. Provide the writer endpoint of a monitored HA service. Configure egress and ingress with the required API, DNS, Prometheus, PostgreSQL and OIDC destinations. Keep the Service private. Choose TLS passthrough or verified HTTPS upstreams when using TLS in the pod. Plain HTTP proxying to that listener fails.

Example `site.yaml` with illustrative rates and a placeholder monitoring endpoint:

```yaml
rbac:
  scope: cluster
prometheus:
  url: https://prometheus.monitoring.example
cost:
  cpuCoreHour: "0.045"
  memoryGiBHour: "0.006"
  currency: USD
  hoursPerMonth: 730
```

```sh
bash kuberight/profiles/install.sh kuberight kuberight --profile kubernetes --profile multi --profile protected -f site.yaml --render
bash kuberight/profiles/install.sh kuberight kuberight --profile kubernetes --profile multi --profile protected -f site.yaml
kubectl -n kuberight rollout status deploy/kuberight
kubectl -n kuberight get pods,pdb,svc
helm history kuberight -n kuberight
```

Confirm readiness, sign in through a trusted certificate, check the data window and test a fresh recommendation on a controlled workload. Back up the database before upgrades. Retain the prior values and revision. Use `helm rollback kuberight REVISION -n kuberight --wait` for an application rollback after checking compatibility. A rollback to an anonymous build requires isolation first. Helm does not restore database rows. Uninstall only the release with `helm uninstall kuberight -n kuberight`. External data and independently managed Secrets remain.

See [pricing and forecast methodology](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/model.md), [integration coverage](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/adapters.md), [operations](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/operations-runbook.md) and the [release checks](https://github.com/krishnamanaiducloud/kuberight/blob/main/docs/certification.md).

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
- Keep access private. Use the protected profile for authenticated decisions.

## Install from Artifact Hub / OCI

Artifact Hub is a catalog; the OCI package and application image are pulled
from Docker Hub. The repository is `oci://registry-1.docker.io/mohankrishna999/kuberight`.

```sh
helm upgrade --install kuberight \
  oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1 \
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
  --version 0.1.0-rc.20.1 --untar

# OpenShift: review the Route and configure namespace/network access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1 -n kuberight --create-namespace \
  -f kuberight/profiles/openshift.yaml

# Fleet-wide inventory: intentionally requests cluster-scoped read access.
helm upgrade --install kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1 -n kuberight --create-namespace \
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
  --version 0.1.0-rc.20.1
helm show chart oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1
```

Important values:

| Value | Default | Notes |
| --- | --- | --- |
| `operationMode` | `recommend` | `observe`, `recommend` or `approval`. Only approval allows explicit Git proposals with a configured provider. No cluster writes. |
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
  --version 0.1.0-rc.20.1 -n kuberight -f values.yaml
helm upgrade kuberight oci://registry-1.docker.io/mohankrishna999/kuberight \
  --version 0.1.0-rc.20.1 -n kuberight -f values.yaml --wait --timeout 5m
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

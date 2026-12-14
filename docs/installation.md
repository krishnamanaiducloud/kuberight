# Installation

KubeRight is a release candidate, not a certified production release. The commands below describe the supplied packaging. Before installing, identify a successful release, inspect its quality-gate run, verify the image and chart signatures, and use the recorded immutable digests. Do not assume the chart's default tag exists.

KubeRight has **no in-app sign-in or API authorization**. Anyone who can reach its Service, Route, or Ingress can read inventory and create or review recommendations; the audit trail records a single anonymous identity. Keep it private by default. If exposing it to users, restrict the route through a trusted identity-aware gateway and network policy. The gateway protects reachability; KubeRight does not consume the gateway's identity headers. Do not expose `/healthz`, `/readyz`, or `/metrics` publicly.

## Prerequisites

- Kubernetes 1.35 or newer and `kubectl` access.
- Helm 3 for configurable installations.
- Pull access to the selected image registries.
- A CNI that enforces `NetworkPolicy` if network isolation is required.
- Prometheus with cAdvisor-compatible container metrics for history, generated recommendations, efficiency, signals, hotspots, and forecasts; kube-state-metrics adds restart/OOM/rollout evidence.
- External PostgreSQL for durable shared API state or any multi-replica API deployment. The chart does not install or operate PostgreSQL.
- Prometheus Operator CRDs only when `metrics.serviceMonitor.enabled` or `metrics.prometheusRule.enabled` is true.
- OpenShift Route API only when `route.enabled` is true.

The production image uses digest-pinned Node and Go builders and a distroless runtime. The separate troubleshooting image adds a BusyBox shell. Both images run as non-root. Treat base-digest changes as reviewed release changes and require both architecture gates before publication.

## Install with Helm

Use a release digest where possible. Replace the examples with digests from the same verified release:

```sh
kubectl create namespace kuberight

helm upgrade --install kuberight charts/kuberight \
  --namespace kuberight \
  --set-string image.digest='sha256:<verified-backend-digest>' \
  --wait --timeout 5m
```

The default is namespace-scoped inventory. It reads workloads only in `kuberight`. To inspect another namespace, install the release there, or explicitly accept cluster-wide read access:

```sh
helm upgrade --install kuberight charts/kuberight \
  --namespace kuberight --create-namespace \
  -f charts/kuberight/profiles/cluster-wide.yaml \
  --set-string image.digest='sha256:<verified-backend-digest>' \
  --wait --timeout 5m
```

Review the rendered ClusterRole before using the cluster-wide profile. It enables read access; it does not enable recommendation application.

Check the deployment and keep the service private while evaluating it:

```sh
kubectl -n kuberight rollout status deployment/kuberight
kubectl -n kuberight port-forward service/kuberight 8080:8080
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
```

## External PostgreSQL and API high availability

Create a database and two least-privilege credentials through your PostgreSQL/provider workflow:

- a serving role allowed to connect and perform the required application DML; and
- a short-lived migration role allowed to create/alter the KubeRight schema and migration objects.

Use `sslmode=verify-full` with a trusted CA where the provider supports it. Store each URL in a Secret without putting it in shell history or a values file. For example, write each URL to a protected temporary file, create the Secret from that file, and securely remove the file through your operating system's approved procedure:

```sh
kubectl -n kuberight create secret generic kuberight-database \
  --from-file=url=/secure/path/serving-database-url

kubectl -n kuberight create secret generic kuberight-database-migrator \
  --from-file=url=/secure/path/migration-database-url
```

Then enable the database and migration hook:

```yaml
database:
  enabled: true
  existingSecret: kuberight-database
  migrate: true
  migrationJob:
    existingSecret: kuberight-database-migrator
```

The `pre-install,pre-upgrade` hook runs the target image's `migrate` command with a bounded deadline. Migrations are embedded, checksummed, transactional per version, and serialized with a PostgreSQL advisory lock. Serving pods receive the serving Secret, never run DDL, and fail startup unless the schema version/names/checksums exactly match the binary.

When `database.migrate=false`, the chart creates no hook. Run the same target image's `migrate` command through a controlled one-shot Job before the Helm operation, then verify the recorded schema and continue. Do not use a different image version to migrate the database.

## Network access and monitoring

The default Service is `ClusterIP`; Ingress and Route are disabled. The NetworkPolicy denies pod ingress by default; when a ServiceMonitor is enabled, its configured monitoring peers are allowed to scrape. For an external Ingress or Route, configure an identity-aware gateway and add only the controller's namespace/pod selectors under `networkPolicy.ingress`. Keep the Service private and do not rely on client-supplied identity headers. `networkPolicy.ingressFromSameNamespace=true` allows every pod in the release namespace and should only be used when all those workloads are trusted.

`/metrics` is also unauthenticated. Keep it reachable only by the monitoring stack. If enabling `networkPolicy.egressIsolation`, add explicit DNS, Kubernetes API, Prometheus, PostgreSQL, OpenCost, Git host, and webhook rules required by your configuration; the chart rejects an egress-isolated configuration that omits the Kubernetes API.

For cluster inventory, the KubeRight ServiceAccount needs its chart-managed list-only RBAC and a mounted ServiceAccount token. The default scope is the release namespace. The `cluster-wide.yaml` overlay grants broader read-only inventory access; review its ClusterRole before use.

## Profiles and platforms

- `profiles/development.yaml` reduces protections for a disposable cluster.
- `profiles/production.yaml` is an HA-shaped API baseline, not production certification. It requires the pre-created `kuberight-database` Secret, enables external PostgreSQL and its migration hook, starts two API replicas, configures an HPA range of 2-6, permits one unavailable replica, and requires zone spreading. Supply a separate migration Secret where possible and verify PostgreSQL capacity, at least two eligible topology domains, backups/restores, ingress/TLS, egress, monitoring, and downstream limits.
- `profiles/openshift.yaml` renders an edge-terminated Route and non-root settings. Confirm the image and chart against the target SCC and cluster version before use.
- `profiles/cluster-wide.yaml` grants cluster-wide read-only inventory permissions.

The chart rejects `replicaCount > 1` or API autoscaling unless `database.enabled=true`. PostgreSQL shares recommendations, idempotency, reviews, policies, fleet and verification state, automation state, audit records, and the durable webhook outbox. It does not add an inventory cache.

Example OpenShift render and install:

```sh
helm template kuberight charts/kuberight -n kuberight \
  -f charts/kuberight/profiles/openshift.yaml > /tmp/kuberight-openshift.yaml
oc apply --server-side --dry-run=server -f /tmp/kuberight-openshift.yaml
helm upgrade --install kuberight charts/kuberight -n kuberight --create-namespace \
  -f charts/kuberight/profiles/openshift.yaml \
  --set-string image.digest='sha256:<verified-backend-digest>'
```

The OpenShift profile keeps the least-privilege, namespace-scoped inventory
default. To discover workloads across every namespace, combine it with the
cluster-wide read-only profile:

```sh
helm template kuberight charts/kuberight -n kuberight \
  -f charts/kuberight/profiles/openshift.yaml \
  -f charts/kuberight/profiles/cluster-wide.yaml \
  > /tmp/kuberight-openshift-cluster-wide.yaml
oc apply --server-side --dry-run=server \
  -f /tmp/kuberight-openshift-cluster-wide.yaml
helm upgrade --install kuberight charts/kuberight -n kuberight --create-namespace \
  -f charts/kuberight/profiles/openshift.yaml \
  -f charts/kuberight/profiles/cluster-wide.yaml \
  --set-string image.digest='sha256:<verified-backend-digest>'
```

This grants cluster-wide read-only inventory access and does not enable apply
mode. Confirm it and the all-namespaces workload permissions:

```sh
oc auth can-i \
  --as=system:serviceaccount:kuberight:kuberight \
  list namespaces
oc auth can-i \
  --as=system:serviceaccount:kuberight:kuberight \
  list deployments.apps --all-namespaces
```

EKS, AKS, and GKE use the standard chart; there are no provider-specific integrations or completed provider certification tests. Supply the platform's ingress class, DNS/TLS, storage class, registry authentication, NetworkPolicy rules, and monitoring labels. Cloud workload identity is not a replacement for the in-cluster service-account token used with the Kubernetes API.

## Standalone manifests

`deploy/manifests` is generated from the chart and fixes the namespace and image reference at generation time. Confirm those images exist before applying. Use Helm when customization is needed.

```sh
kubectl apply --server-side --dry-run=server -f deploy/manifests/kuberight.yaml
kubectl apply --server-side -f deploy/manifests/kuberight.yaml
```

For cluster-wide read-only inventory on OpenShift:

```sh
oc apply --server-side --dry-run=server \
  -f deploy/manifests/kuberight-openshift-cluster-wide.yaml
oc apply --server-side \
  -f deploy/manifests/kuberight-openshift-cluster-wide.yaml
oc rollout status deployment/kuberight -n kuberight
```

The production manifest does not include Prometheus Operator resources by
default. Both OpenShift manifests need the Route API. Use
`kuberight-openshift.yaml` for namespace-scoped inventory or
`kuberight-openshift-cluster-wide.yaml` for read-only inventory across all
namespaces.

## Upgrade, rollback, and removal

Render and review changes first, pin new digests, back up external PostgreSQL, and test the backup restore before upgrading. Do not use `--no-hooks` when `database.migrate=true`:

```sh
helm template kuberight charts/kuberight -n kuberight -f current-values.yaml > rendered.yaml
kubectl apply --server-side --dry-run=server -f rendered.yaml
helm upgrade kuberight charts/kuberight -n kuberight -f current-values.yaml --wait
```

The pre-upgrade hook migrates PostgreSQL before new serving pods start. Verify the hook Job, serving-pod schema checks, readiness, inventory, network access controls, and a low-impact analysis before accepting the deployment.

Prefer rolling forward if application validation fails after a schema migration. Helm rollback changes Kubernetes resources but does **not** run migration down scripts, and the older binary rejects a newer schema. If a binary rollback is unavoidable, quiesce writes and follow a tested database procedure that restores the pre-upgrade backup to a separate/controlled database endpoint before reverting the application. Do not run embedded down SQL manually against production data without a separately verified recovery plan.

Without PostgreSQL, a rollback or restart cannot recover in-memory recommendation, idempotency, review, or audit history. `helm uninstall kuberight -n kuberight` removes chart-managed resources but not the external database or externally managed Secrets; inventory can be read again from Kubernetes.

See the [operations runbook](operations-runbook.md) for failure diagnosis and [Helm values](helm-values.md) for configuration details.

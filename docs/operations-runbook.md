# Operations runbook

## Stress validation in the local 0.1.0-rc.20.1 candidate

**After an OOM kill**, treat displayed sizes as estimates. A failed allocation may exceed every sampled peak. A confirmed kill blocks approval even when coverage is otherwise sufficient. Review allocation failures and memory usage under representative load, then collect a clean window before approving a change. Incomplete data still blocks approval.

Check the selected window and last sample times before using a percentile. CPU is the busiest matching replica's rate over at least two minutes. Working set uses the highest sample in the step. Short peaks can fall between scrapes. A 15-second chart and a one-minute recommendation can therefore differ. For Prometheus scraping every 15 seconds, a one-minute recommendation step keeps several observations per bucket. Short lookbacks are useful for diagnosis. Do not reduce requests until the coverage checks pass.

The demand panel shows the peak share of throttled CFS periods and highlights a working set that reached 85% of the current memory limit. This is a review threshold. Only a timestamped OOM termination proves a kill on the timeline. KubeRight reports a missing series as unavailable. Jobs use their terminal conditions for health. A completed Job can have zero active pods. Job cost at continuous utilization is a scenario. Actual cost depends on duration and run frequency.

For a CPU utilization HPA, compare the active controller reading with both request totals. Changing one request changes the denominator. The estimate keeps demand fixed and applies both replica bounds. It cannot predict stabilization delays, pending pods or additional metrics. Check the actual HPA and its events before a rollout. All scenarios are advisory.


## Container review during an upgrade

Back up PostgreSQL and save the installed values and chart digest. Compare workloads before and after rollout. Retain the previous values and review the default Git write restriction. Confirm the mode banner, namespace scope, pod identities, price sources, startup samples, workload totals and server resize discovery. Test one authorized export. A missing CPU target on the HPA warrants a metrics API check. Avoid changing requests while the scaling denominator is unclear. For a database outage expect protected operations to fail closed. Restore connectivity to the same database, check readiness, session continuity and record counts, then resume reviews. Use the rollback procedure below on regression.

Default access is private and read-only. Enable PostgreSQL, native TLS and the protected identity profile for authenticated decisions. See [the identity guide](identity.md).

## First response

Capture the release revision, exact image digest, pod state, events, readiness response, and recent logs before restarting anything:

```sh
helm status kuberight -n kuberight
kubectl -n kuberight get deploy,pod,svc,pdb,networkpolicy -o wide
kubectl -n kuberight get job -l app.kubernetes.io/component=migration
kubectl -n kuberight describe pod -l app.kubernetes.io/instance=kuberight
kubectl -n kuberight logs deploy/kuberight --all-containers --since=30m
kubectl -n kuberight port-forward service/kuberight 8080:8080
curl -i http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/readyz
```

Logs are JSON and include request ID, route, status, duration, and remote address. There is no authenticated user subject. Use the response `X-Request-ID` to correlate a client failure; never include credentials or sensitive workload data in an incident report.

## Health and readiness

- `/healthz` checks only that the process can serve HTTP. A healthy response does not prove network access is restricted, Kubernetes inventory works, data is fresh, or optional dependencies are available.
- `/readyz` checks configuration, the recommendation repository, and inventory when configured. HTTP 503 with `configuration: invalid` indicates invalid startup configuration; `repository: unavailable` points to PostgreSQL/in-process repository failure; `dataProvider: unavailable` points to inventory Kubernetes API access. The legacy `authentication` field mirrors configuration validity and does not mean users were authenticated. Prometheus and forecasting are optional and report `degraded` without failing base readiness; their feature routes can still fail.
- A crash before HTTP startup often means invalid environment configuration or failure to construct an in-cluster client. Inspect logs and the rendered deployment.

Do not treat readiness as a security check. Correct the dependency, RBAC, network path, or configuration that caused the failed check.

## Network access and authorization boundary

Default access is private and read-only. Enable PostgreSQL, native TLS and the protected identity profile for authenticated decisions. See [the identity guide](identity.md).

For an inventory `403` or missing records, check the KubeRight ServiceAccount's Kubernetes RBAC and selected chart scope. The user identity of the HTTP caller is not evaluated by the application. Confirm expected read access and denied write access:

```sh
kubectl auth can-i list deployments.apps -n '<namespace>' \
  --as=system:serviceaccount:<release-namespace>:<service-account>
kubectl auth can-i patch deployments.apps -n '<namespace>' \
  --as=system:serviceaccount:<release-namespace>:<service-account>
kubectl auth can-i get secrets -n '<namespace>' \
  --as=system:serviceaccount:<release-namespace>:<service-account>
```

Expected results: required inventory list calls are `yes`; workload patch and Secret reads are `no`. Check update/delete, pod eviction, and exec permissions as well. Adjust resource names and namespace for the release. KubeRight's application API does not support workload apply mode.

## Inventory failures or partial data

Check the release scope and ServiceAccount read rights:

```sh
kubectl auth can-i list deployments.apps -n kuberight \
  --as=system:serviceaccount:kuberight:kuberight
kubectl auth can-i list horizontalpodautoscalers.autoscaling -n kuberight \
  --as=system:serviceaccount:kuberight:kuberight
```

Optional KEDA or VPA API absence appears as a warning in collection status and should not erase successful core inventory. Namespace scope intentionally does not list nodes or all namespaces. Hotspot attribution additionally lists pods and follows their owner references; missing pod-list RBAC makes that route unavailable rather than guessing from pod names. If all records are missing, inspect API audit logs, NetworkPolicy egress, DNS, service-account token mounting, and client-go QPS/burst settings.

KubeRight currently reads inventory on requests; there is no informer cache to repair or resync despite the accepted resync configuration value.

## PostgreSQL and migrations

When PostgreSQL is enabled, confirm the serving and migration Secret references point to the intended database. Production deployments should use distinct DML and DDL roles; if the migration setting intentionally reuses the serving Secret, record and review that privilege exception. Never print or paste Secret values into an incident transcript.

The chart's `pre-install,pre-upgrade` hook runs the target backend image with the `migrate` argument. The Job has a Kubernetes deadline and the process has its own two-minute migration context. It acquires a PostgreSQL advisory lock, verifies all previously recorded names/checksums, and applies each pending version in a transaction. A successful hook is removed; a failed hook normally remains for inspection:

```sh
kubectl -n kuberight get job -l app.kubernetes.io/component=migration
kubectl -n kuberight logs job/kuberight-migrate
kubectl -n kuberight describe job kuberight-migrate
```

Adjust the Job name for an overridden release/fullname. Check Secret keys, DNS/TLS, NetworkPolicy egress, database connection limits, lock contention, and DDL privileges. Do not bypass a failed hook with `--no-hooks`.

Serving pods always set migration off and perform read-only schema verification. They fail startup if a migration is missing, modified, non-contiguous, or newer than the binary. Standalone processes also default `KUBERIGHT_DATABASE_MIGRATE=false`; initialize or advance the schema with a controlled one-shot `kuberight migrate` command using the exact target image.

Migration 3 installs an append-only trigger on `audit_events` that rejects update, delete, and truncate statements. Treat the database administrator boundary separately: a privileged operator can change triggers, so export audit data to an external immutable system when policy requires tamper resistance or long retention.

## Metrics and alerts

Scrape `/metrics` only on a trusted network. Useful series are:

- `kuberight_http_requests_in_flight`
- `kuberight_http_requests_total{method,route,status}`
- `kuberight_http_request_duration_seconds_sum{method,route,status}`
- `kuberight_recommendations_total{confidence,risk}`
- `kuberight_webhook_events_total{outcome}` when webhooks are configured

Optional `kuberight_recommendation_*` gauges expose current/proposed requests and limits, review status, confidence/risk/source, and configured-price savings per container. They are disabled by default because workload labels appear on an unauthenticated endpoint.

The duration metric exports a sum but no histogram buckets. A matching `kuberight_http_requests_total` rate can be used for a mean, but latency quantiles are unavailable. The bundled `KubeRightHighHTTPErrorRate` rule selects the emitted `status` label. The deployment-unavailable rule depends on kube-state-metrics; verify both rules against your Prometheus stack before relying on paging behavior.

Prometheus feature queries are bounded globally within each API pod by `prometheus.maxInFlight` (default 8), in addition to query point, range, response-size, and timeout limits. Increasing API replicas multiplies both this downstream concurrency and the possible database pool size.

## CPU and memory signal triage

- Start with the Integrations metric-coverage view and the workload's observation window. Missing metrics are unavailable, not zero. PSI requires compatible cgroup v2/kubelet/exporter support; a missing PSI family means pressure-based checks cannot run.
- Review CPU usage/peaks, CFS throttling, CPU PSI, node pressure, replica counts, and autoscaler state together. Throttling is quota enforcement; PSI indicates task wait/pressure. Neither signal by itself proves the node or application is the root cause. Do not lower CPU based on a low average when the evidence shows limit pinning, throttling, pressure, or incomplete replica coverage.
- Review memory working set, memory pressure, per-replica peaks, OOM/restart timestamps, pod events, and workload rollouts. Working set is not JVM heap or RSS. Cache growth alone does not establish a leak. KubeRight's rising-memory trend is a possible-leak warning and a reduction safeguard, not a leak diagnosis; it does not calculate a validated time-to-limit or OOM probability.
- For runtime-specific questions, record relevant application-level telemetry from the operator's approved monitoring source. KubeRight currently uses JVM hints for sizing only; it does not scrape heap/GC/native memory or provide full runtime diagnostics. Do not exec into application containers or start profilers as part of this runbook.
- Treat KubeRight explanations as evidence and hypotheses, not causal proof. Preserve observation windows, workload/pod UID, relevant Prometheus query results, Kubernetes events, and contradictory signals when escalating. A recommendation regression alert is post-change verification, not a prediction that every future regression will be prevented.
- Run controlled leak, OOM, throttling, and imbalance scenarios only in an isolated disposable cluster with synthetic workloads. Never inject resource stress into production or a shared cluster. KubeRight remains read-only; mitigation and rollback are operator/GitOps decisions.

## Capacity and overload

The Go API bounds request bodies and request duration, but has no cross-replica client rate limiter. Watch CPU/memory, throttling, OOM events, in-flight requests, PostgreSQL saturation, Prometheus concurrency, and 429/5xx responses. Do not increase API replicas while using the in-process store. With external PostgreSQL, the chart allows scaling and the production-shaped profile uses 2-6 replicas; size `database.maxConns × maxReplicas`, downstream query capacity, topology domains, and PDB behavior before enabling it. No tested scale envelope or availability SLO exists.

Forecasting runs in the Go API process; there is no ML service, model store, or separate forecasting deployment to scale. Forecast results are advisory and include confidence, accuracy, and warnings. A successful HTTP response does not mean the forecast had enough history for a validated model; inspect those fields before relying on it.

## Upgrade and rollback

1. Confirm all release gates for the target tag and record both image digests.
2. Back up the current values. If PostgreSQL is enabled, take and test a consistent pre-upgrade backup and record the current schema versions.
3. Render the exact change, including the migration hook, and run API-server dry-run against the target cluster.
4. Upgrade with immutable digests and hooks enabled. The pre-upgrade Job must succeed before the serving rollout.
5. Check hook logs, health, readiness, repository status, authentication, inventory, Prometheus features, and a low-impact dry-run recommendation.

```sh
helm get values kuberight -n kuberight -a > values-before-upgrade.yaml
helm template kuberight charts/kuberight -n kuberight -f values-next.yaml > rendered.yaml
kubectl apply --server-side --dry-run=server -f rendered.yaml
helm upgrade kuberight charts/kuberight -n kuberight -f values-next.yaml --wait --timeout 5m
```

If validation fails before any database migration, a normal chart rollback may be sufficient:

```sh
helm history kuberight -n kuberight
helm rollback kuberight <previous-revision> -n kuberight --wait --timeout 5m
```

After a migration succeeds, prefer rolling forward to a corrected compatible image. Helm rollback does not execute down migrations, and an older binary intentionally refuses a newer schema. If a binary rollback is unavoidable, quiesce writes and follow a rehearsed procedure that restores the pre-upgrade backup to a separate/controlled database endpoint before reverting the application. Do not execute embedded down SQL manually against production data as an emergency shortcut. API compatibility is still preview-level, so test clients against the target contract.

## Backup and restore

KubeRight does not schedule or manage backups. When PostgreSQL is configured, use the database/provider's consistent backup mechanism for both schema and data, encrypt the backup, record the KubeRight image/schema version, and regularly test a restore into an isolated database with the matching image. Recommendations, idempotency claims, reviews, policies, fleet and verification state, notification outbox entries, and audit events are part of that database. The audit trigger is restored as schema; an external immutable audit export remains an operator responsibility.

In in-process repository mode, control-plane records cannot be backed up or recovered after restart. Inventory can be read again from Kubernetes and metrics remain in Prometheus.

With PostgreSQL, pending and dead-lettered webhook events are stored in the database outbox and can be listed or replayed through the network-reachable notification API after restore. The API has no user authentication; restrict it at the network boundary. Events that fell back to the in-memory queue because the outbox was unavailable are not part of a database backup and cannot be replayed. Monitor delivered/failed/dropped counters and make receivers idempotent using the delivery identifier.

## Credential rotation

- Rotate PostgreSQL and webhook Secrets with the external provider, update the Kubernetes Secret, then roll the API pods. A migration credential need not be available to serving pods.
- Rotate registry credentials independently and confirm new pods can pull by digest before revoking old credentials.

Never print secret data in an incident transcript. Kubernetes Secret updates injected as environment variables do not update a running process.

## Escalation evidence

When filing a non-security issue, include sanitized command output, timestamps/time zone, cluster distribution/version, chart revision, image digest, selected profile, readiness JSON, request IDs, and minimal reproduction. Remove bearer tokens, Secret data, kubeconfigs, tenant names, workload samples, and other sensitive identifiers. Report security issues privately according to [SECURITY.md](../SECURITY.md).

## Protected deployment recovery

Use the [identity configuration](identity.md). Before upgrading, record the image digest, chart version, Helm revision and site-specific values in the private change record. Run pg_dump in custom format with a dedicated backup identity, encrypt it and restore into an independent empty database with pg_restore --exit-on-error. Compare recommendation IDs, payloads, review states and audit totals. Back up identity and TLS Secrets through the secret manager. Set database retention and scheduled restore drills with the DBA.

PostgreSQL is external. During writer loss check readiness and expect protected requests to fail closed. Do not acknowledge decisions from cached reads. For manual failover, stop writes, fence the former writer and verify replication position and acceptable lag. Promote only the selected standby through your database controller, verify pg_is_in_recovery() is false and repoint the writer endpoint. Rotate the connection Secret and roll the application if the endpoint changed. Confirm the session, create one fresh test decision, read it through the second replica and reconcile the audit count. Rejoin the former primary only after resynchronization. Never permit concurrent writers.

For rollbacks, isolate the network first if returning to a pre-identity version. Preserve DB schema version 8 and the additional portal tables. Run the migration hook on the forward upgrade. Review downtime separately for single instances. A port-forward selects a pod and can drop on replacement. Reconnect locally or use a real Service with a protected ingress for continuity tests.

Monitor /readyz separately from /healthz. Scrape /metrics from trusted networks only. Alert on missing samples, HTTP 5xx, saturation, replication lag, certificate expiry and failed backups. Verify alert delivery locally. A NetworkPolicy manifest depends on an enforcing CNI.

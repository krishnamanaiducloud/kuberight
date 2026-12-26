# Local accuracy and delivery checks

Use a clean Linux checkout, a disposable local Kind lab, a private PostgreSQL
test database, an authenticated kubeconfig and a loopback OCI registry. Start
the labeled sample workloads and monitoring before running the checks. Retain
the original installation until a separate canary succeeds. Provision quotas
and a restricted harness identity for copied workloads. The service account
of the application must be unable to mutate workloads. Keep API and
Prometheus forwards on loopback and protect the output directory.

Run this from the root of the reviewed commit. Use Python 3.10+, Git, Bash,
Go with cgo and race support, Node and npm, the Playwright browser binaries,
Helm 3 as `helm3`, Helm, kubectl, Docker Buildx with the OCI exporter, ORAS,
jq, Prometheus, promtool and the release security tools. Set
`KUBERIGHT_TEST_DATABASE_URL` privately for the disposable database. The
integration tests can change its contents. Never point that variable at a
serving database.

```bash
umask 077
site="$HOME/.config/kuberight/lab"
state="$HOME/.local/state/kuberight/accuracy/experiment-1"
run=(python3 -B scripts/accuracy.py --run-id experiment-1 --state "$state"
     --lab "$site/lab.json" --adapter "$site/adapter.sh"
     --input "$site/values.yaml")
"${run[@]}"
# Resume with the identical inputs after correcting a transient failure.
"${run[@]}" --resume
```

Use `--through browsers` for the first invocation during observation.
Resume without that option after the complete one-hour window and two
minutes of rate warm-up. Elapsed time alone cannot satisfy the evidence
checks. Jobs run once per invocation, with timeouts. A new commit, changed
fixture, changed workload UID or a new collection belongs in a fresh run.
Repeat `--input` for all frozen helper files and datasets. Keep live secrets
out of these files. Preserve the receipt in `run.json` and its stage
directories together. Completed stages are reused only after verifying the
input identity and all output hashes. Records of failed attempts remain in
the journal. A successful run describes execution, not production approval.

## Lab contract

Supply the actual namespace UIDs from the reviewed Kind context. Include
every namespace touched by the site hooks. The inventory maps each
`Kind/name` to the specific container to measure. Use unique workload names
because the audit binds decisions by filename. The example is a template.

```json
{
  "context": "kind-sandbox",
  "api": "http://127.0.0.1:19815",
  "prometheus": "http://127.0.0.1:19791",
  "registry": "127.0.0.1:5000",
  "uids": {"kube-system": "<cluster uid>", "samples": "<namespace uid>"},
  "sizingStart": "<first continuous sample in UTC>",
  "forecastSubject": "steady",
  "subjects": {"samples": {"Deployment/steady": "worker"}}
}
```

The explicit Bash adapter is trusted operator code. Review it before running
and keep a copy with the private evidence. This checkout does not provision
a cluster or guess database credentials, topology, sample traffic or
rollback revision. The runner calls the adapter with one stage name, the
candidate archive extracted in its working directory, and these variables.

- `KR_RUN`, `KR_SHA`, `KR_LAB` and `KR_DIR` identify the run, revision,
  private configuration and new evidence directory.
- `KR_SOURCE`, `KR_BUILD`, `KR_REGISTRY` and `KR_MEASURE` point to earlier
  verified stage directories when available. `KR_REGISTRY_ADDR` is the
  loopback address. `KR_API` and `KR_PROM` are local HTTP endpoints.

| Hook | Required site checks |
| --- | --- |
| checks | Validate OpenAPI compatibility and schemas, confirm database coverage and inspect any skip. |
| security | Check source and credentials, strict platform schemas and rejection cases, scan each archive with fresh Trivy and Grype databases, validate provenance and save SBOMs. |
| install | Verify the retrieved package, load the native digest, test the other architecture separately, check a canary, back up and restore to an isolated target, rehearse upgrade, rollback and recovery, and verify data continuity. Restore the previous revision on failure. |
| browsers | Check the read-only identity, version and protected live fixtures before the desktop and mobile suite. |
| measure | Check both replica audits, controlled negatives, and the independent forecast ledger. Preserve exclusions. |
| treatment | Apply only eligible changes to isolated copies with random order and identical warm-up, data and traffic. Roll back on regression. Record zero eligible pairs as unproven. |

Every hook must fail closed. Verify context, namespace and UIDs immediately
before writes. Never run a hook supplied by an untrusted bundle. Keep
mutable logs and database dumps outside stage output. The repository runs
the regression and fixture suites, builds the two Linux images and chart,
checks local OCI round trips, exercises both browser modes, captures normal
and high-criticality dry runs and checks all nine API horizons. Inspect the
[forecast procedure](forecast-validation.md) and [replica audit](../scripts/eligibility/README.md)
for separate replay and acceptance checks. Run the forecast verifier with
`--require-ready` when deciding whether to promote. Local provenance cannot
replace trusted signatures. No step publishes to a public registry, tags a
release or requests a workflow.

## Interpreting a constrained control

A high CPU request or limit in a preview can be protective. When mean CFS
throttling reaches 25%, its interval P95 reaches 50%, or mean CPU wait
pressure reaches 20%, KubeRight withholds approval and preserves the memory
request and limit as floors. More work can run after CPU relief. Measure a
fresh window at that load before deciding how much memory to release. A
single throttled interval still protects CPU without implying sustained
contention. Inspect the assessment status before using any preview amount.

Check the range-query coverage and the sample counts aligned to UTC. The
90% replica-time floor applies to both. A Pod contributes at most its own
Running count to the aligned total, so surplus observations from one UID
cannot make up for missing observations on another. The separate 80%
per-Pod floor remains in force. Raw counts bound the possible overlap.
Inspect the native replica audit before a controlled trial.

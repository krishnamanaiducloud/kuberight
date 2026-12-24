# Replica eligibility audit

This read-only diagnostic compares KubeRight decisions with native cAdvisor and
kube-state-metrics (KSM) samples. It never changes resources or decides whether
to apply a recommendation. A successful audit can include abstentions and
negative controls.

Use Python 3.10 or newer with the standard library. Capture normal and high
criticality decisions in separate directories. Each directory contains

- `inventory.json`, a list of objects with `namespace`, `kind`, `workload`,
  `container`, workload `uid`, RFC 3339 `created`, `replicas` and the Kubernetes
  container `resources` object. Use unique workload names within each directory.
- `<workload>.json` for every item, containing `request`, numeric `http` status and
  `result` from `POST /api/v1/recommendations:generate`. Use `dryRun: true`,
  a one-hour recommendation window and a 15-second step. Keep any failed HTTP
  results in the capture. The reporter checks inventory identity and workload
  UID against the decision and rejects a different window or step.

Port-forward the corresponding Prometheus service to a loopback HTTP port.
The live mode rejects credentials, proxies, redirects and non-loopback origins.
Store all outputs outside the source tree. Raw labels may identify private
workloads. Each output directory must be new.

```sh
python3 -B -m unittest discover -s scripts/eligibility
python3 -B scripts/eligibility/report.py --decisions "$CAPTURE" \
  --prometheus http://127.0.0.1:19791 --out "$EVIDENCE/live"
python3 -B scripts/eligibility/report.py --decisions "$CAPTURE" \
  --replay "$EVIDENCE/live/samples.json.gz" --out "$EVIDENCE/replay"
cmp "$EVIDENCE/live/replicas.csv" "$EVIDENCE/replay/replicas.csv"
```

The reporter produces `workloads.csv`, `replicas.csv`, `scrapes.csv` and
`summary.json`. Live collection also writes `samples.json.gz`. Replay requires
the same inventory and decision bytes. An unavailable decision or an API
completeness claim contradicted by native evidence returns a nonzero status
after writing the tables. A query failure aborts collection. Check the
diagnostic columns even after a successful run.

## Reading the evidence

- The requested hour has 240 left-open 15-second subquery steps on the UTC
  evaluation grid. The API's inclusive workload history can have 241 points.
  Workload creation bounds the evidence interval. KSM controller chains,
  creation times and pod UIDs yield `uid_steps`. Each replica's
  `running_steps` is the observed denominator for its CPU, working set, CFS
  and resource columns. Missing owner evidence can shrink this denominator.
  Inspect expected replicas, workload steps, UID coverage and target gaps
  together. No running history proves neither zero demand nor zero risk.
- CPU needs two native counter samples in 120 seconds. Working set needs a
  native sample in the last 15 seconds. The API can include rates after the
  pod stopped. The audit counts only Running slots and reports API totals
  alongside them. Scrape cadence and the native cAdvisor timestamps can differ.
- CFS pairs must match by labels and timestamps. A measured idle interval
  counts toward coverage, but a positive periods denominator must occur during
  the window. A pod without a CPU limit can legitimately lack CFS counters.
  Its throttling remains unknown. Inspect quota controls separately.
- Resource columns compare the template quantity in cores or bytes against
  KSM gauges at each Running step. An unset limit stays blank. Zero observed
  values and missing gauges have separate representations.
- Restart counters need a known baseline and no resets. Only a matching
  timestamp and OOMKilled reason establish an OOM. An exit code of 137
  remains ambiguous. Distinct confirmed OOMs are lower bounds. A successful
  termination needs the Completed reason and exit code zero. Missing
  attribution never establishes a clean restart history.
- `scrapes.csv` gives target failures and the longest gap, including the
  window edges. Results are retrospective. A scrape ingested after decision
  time can change a boundary count. Retain the exact raw capture and review
  discrepancies before interpreting a decision.

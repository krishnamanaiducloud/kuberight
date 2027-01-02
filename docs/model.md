# Pricing, safety and forecasting

## Stress validation in the local 0.1.0-rc.20.1 candidate

**After an OOM kill**, treat displayed sizes as estimates. A failed allocation may exceed every sampled peak. A confirmed kill blocks approval even when coverage is otherwise sufficient. Review allocation failures and memory usage under representative load, then collect a clean window before approving a change. Incomplete data still blocks approval.

Check the selected window and last sample times before using a percentile. CPU is the busiest matching replica's rate over at least two minutes. Working set uses the highest sample in the step. Short peaks can fall between scrapes. A 15-second chart and a one-minute recommendation can therefore differ. For Prometheus scraping every 15 seconds, a one-minute recommendation step keeps several observations per bucket. Short lookbacks are useful for diagnosis. Do not reduce requests until the coverage checks pass.

The demand panel shows the peak share of throttled CFS periods and highlights a working set that reached 85% of the current memory limit. This is a review threshold. Only a timestamped OOM termination proves a kill on the timeline. KubeRight reports a missing series as unavailable. Jobs use their terminal conditions for health. A completed Job can have zero active pods. Job cost at continuous utilization is a scenario. Actual cost depends on duration and run frequency.

For a CPU utilization HPA, compare the active controller reading with both request totals. Changing one request changes the denominator. The estimate keeps demand fixed and applies both replica bounds. It cannot predict stabilization delays, pending pods or additional metrics. Check the actual HPA and its events before a rollout. All scenarios are advisory.


## Container sizing and workload impact

KubeRight uses the busiest matching replica of each named container per interval for sizing. It never divides pod demand among containers. Scrape windows can smooth peaks. Only live advice with matching identity, generation, fingerprint, role, current resources, adequate evidence and an eligible decision enters the combined projection. Other containers keep their template settings. Refresh the page after a rollout. The table may show older decisions for reference. A pod budget or a combined QoS change prevents automatic substitution.

For each resource, accumulate native sidecars in startup order. Every one-shot init overlaps only the sidecars already started. Take the larger of the biggest startup stage and the running app plus sidecar sum, then add overhead. A declared pod request replaces that resource's container-derived base. A missing limit leaves the corresponding ceiling unknown or uncapped. Debug containers never contribute. For desired continuous capacity multiply by desired replicas, excluding batch jobs from group totals. Group by the controller's `team` label. Unlabelled workloads stay unassigned.

One-shot init planning shows an upward-only scenario with 20% headroom on sampled peaks, holding missing or unset resources. It has no automatic approval path. Check complete starts, throttling, deadlines and admission policies manually. A conventional sidecar declared in `containers` remains a regular named container. The startup split uses the first 120 seconds of reported container age. Rate windows may cross the boundary. A transient boost can alter admitted resources. This view cannot infer that a boost reduced startup time.

A workload forecast sums aligned per-container replica maxima and multiplies by the current desired replica count. It requires complete identity coverage and 1–16 running containers, including native sidecars. The result is conservative because the maxima can come from different replicas. Namespace forecasts sum reporting containers before memory peak selection. Scrape gaps, duplicate scrape targets or changing inventory bias the result. Use a single-cluster, deduplicated Prometheus. Linear growth and daily or weekly cycle estimates require contiguous intervals. Intervals crossing a limit flag risk, without predicting a specific throttle or OOM event. Held-out WAPE divides total absolute error by total observed demand. A chart with insufficient evidence cannot establish future accuracy.

The detail view prices effective scheduled requests, including init floors. Savings ledger entries separately price individual changes. They can overstate reclaimable node savings when an init floor, another resource, topology, PDBs, Karpenter or autoscaler policy binds. Never add ledger savings to scenario deltas. Node fit counts potential destinations for one extra pod by allocatable resources and pressure. Validate full placement in node impact. Reporting-container usage excludes node services and unsampled series.

## Monthly estimates

A price applies to a request, per container and per replica. Use CPU millicores divided by 1000 and memory bytes divided by 1,073,741,824. Multiply each by its hourly rate and multiply the sum by the recorded replica count and hours in the modeled month. The default is 730 hours. Valid overrides are whole numbers from 1 to 744. Both rates are required for manual pricing. The ISO currency selects display units without performing conversion. OpenCost namespace rates take precedence when configured. Missing prices stay unavailable.

For example, 500m and 512 MiB on two replicas for 720 hours at USD 0.045 per core-hour and USD 0.006 per GiB-hour cost USD 36.72 in the request model. A positive difference means a reduction. A negative value means higher modeled cost. The Savings calculator accepts signed changes in aggregate cores, memory, storage and transfer. Add storage GiB times the monthly rate and transferred GiB times the rate per GiB. Input changes remain in browser memory. They do not change the deployed rates.

Theoretical, eligible, approved, externally observed and verified estimates overlap. Never add them. A verified resource change still needs billing allocation and a comparison baseline for a dollar claim. Inspect capacity packing and minimum node counts separately. Actual invoice savings, provider rate sync, FX conversion and automatic chargeback are outside this release.

## Safety and forecasts

Use Workloads to inspect history, replica completeness, recent changes, throttling, restarts, OOM history and autoscalers. Review the recommendation's recorded percentile, policy bounds, confidence, hold reasons and evidence window. A short or incomplete series can conceal an infrequent peak. A JVM heap, initialization burst, sidecar or batch run needs representative coverage. Treat unknown telemetry as unknown. Synthetic inputs are self-reported and cannot establish live UID verification.

Forecasting uses the built-in time-series engine with a user-selected resource, horizon, confidence level and step. Require at least 48 measured slots, 80% retained coverage and one horizon of measured history. Memory additionally compares a median pairwise slope over up to 96 recent training slots. A selection block with at least 80% measured targets may contribute at its original lead times. Only the training prefix can be interpolated. Missing calibration or evaluation targets cannot establish reliability. A partial forecast remains advisory with confidence at most 30%. Review training, model selection, held-out error and intervals before extrapolating. See [forecast validation](forecast-validation.md). Forecast intervals express uncertainty under model assumptions. They are unsuitable as a guarantee or automatic capacity decision.

Approve after confirming workload identity, team ownership, policy, resource quotas and the maintenance window. Snooze defers a pending decision for 24 hours in PostgreSQL. Export reviewed changes through GitOps. Check the resulting rollout, availability and pressure signals. Retain the previous manifest and revert in version control if regressions appear.

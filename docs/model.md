# Pricing, safety and forecasting

## Monthly estimates

A price applies to a request, per container and per replica. Use CPU millicores divided by 1000 and memory bytes divided by 1,073,741,824. Multiply each by its hourly rate and multiply the sum by the recorded replica count and hours in the modeled month. The default is 730 hours. Valid overrides are whole numbers from 1 to 744. Both rates are required for manual pricing. The ISO currency selects display units without performing conversion. OpenCost namespace rates take precedence when configured. Missing prices stay unavailable.

For example, 500m and 512 MiB on two replicas for 720 hours at USD 0.045 per core-hour and USD 0.006 per GiB-hour cost USD 36.72 in the request model. A positive difference means a reduction. A negative value means higher modeled cost. The Savings calculator accepts signed changes in aggregate cores, memory, storage and transfer. Add storage GiB times the monthly rate and transferred GiB times the rate per GiB. Input changes remain in browser memory. They do not change the deployed rates.

Theoretical, eligible, approved, externally observed and verified estimates overlap. Never add them. A verified resource change still needs billing allocation and a comparison baseline for a dollar claim. Inspect capacity packing and minimum node counts separately. Actual invoice savings, provider rate sync, FX conversion and automatic chargeback are outside this release.

## Safety and forecasts

Use Workloads to inspect history, replica completeness, recent changes, throttling, restarts, OOM history and autoscalers. Review the recommendation's recorded percentile, policy bounds, confidence, hold reasons and evidence window. A short or incomplete series can conceal an infrequent peak. A JVM heap, initialization burst, sidecar or batch run needs representative coverage. Treat unknown telemetry as unknown. Synthetic inputs are self-reported and cannot establish live UID verification.

Forecasting uses the built-in time-series engine with a user-selected resource, horizon, confidence level and step. At least 48 observations and sufficient holdout history are required. Data gaps can shorten the usable window. Review training, model selection, held-out error and intervals before extrapolating. See [forecast validation](forecast-validation.md). Forecast intervals express uncertainty under model assumptions. They are unsuitable as a guarantee or automatic capacity decision.

Approve after confirming workload identity, team ownership, policy, resource quotas and the maintenance window. Snooze defers a pending decision for 24 hours in PostgreSQL. Export reviewed changes through GitOps. Check the resulting rollout, availability and pressure signals. Retain the previous manifest and revert in version control if regressions appear.

# 0.1.0-rc.20.1 · Release candidate

- Preserve time gaps when comparing memory trends. Add measured-only scoring for sufficiently complete model selection windows and a robust memory slope. Keep calibration, holdout and external backtest targets complete. Show limited evidence and short forecast horizons in Forecasting.

- Use active HPA utilization and include native sidecars in the CPU request denominator. Bound each projected replica count.
- Match timestamped OOM records to individual pod UIDs, retain confirmed kills during short histories and display memory and throttling peaks.
- Filter analysis windows by sample resolution. Use Job conditions for completion and label continuous cost scenarios.

# 0.1.0-rc.19.1 · 2027-01-01

- Added per-container evidence, admission snapshots, workload projections, scoped forecasts and custom scenarios.
- Corrected inventory totals, VPA targets and reviewed YAML for native sidecars and removed limits.
- Require explicit approval mode for Git proposals. Existing automatic Git integrations must review their mode on upgrade. No workload mutations are supported.

# 0.1.0-rc.18.1 · 2027-01-01

- Added opt-in protected access with PostgreSQL sessions, TOTP and OIDC. The default is anonymous read-only.
- Added review snooze, configurable model hours, scenario pricing, visible safety explanations and light mode.
- Corrected inventory search, profile validation and HA termination behavior.

# Reproduce a forecast validation run

Use this procedure from the repository root in WSL2 or Linux. The offline steps need Git, Python 3.10 or later, the Go version in `go.mod` and the project's Go modules. A source archive without Git history can run the synthetic checks. For the RC15 comparison use a full checkout containing commit `9e5854d7b86b6a9c8a6b9608e53febbbafe15989`. Live measurement additionally needs a read-only Prometheus connection on loopback, with kubelet and kube-state-metrics series. The collector never changes a workload.

## Recheck incomplete histories

Run `go test -count=1 ./internal/forecast ./internal/httpapi` to exercise missing slots, irregular timestamps, freshness and the short memory horizons. For real replays, freeze the training observations and compare predictions with later measured values by their original lead times. Record both the measured and planned target counts. Never compress time or fill missing labels. Exclude incomplete target windows from formal calibration and strict backtest scores. Report exploratory partial-window errors separately.

## Check the harness

```sh
umask 077
out=$(mktemp -d)
runner=scripts/forecast_validation/validate.py
go test -race ./cmd/forecast-validation ./internal/forecast
python3 -B -m unittest discover -s scripts/forecast_validation
python3 -B "$runner" run --output "$out/fixtures" --run-id fixtures
python3 -B "$runner" verify --output "$out/fixtures" --run-id fixtures
```

The Go command also accepts a stream of JSON objects. For example, inspect the fold budget for a 24-hour forecast at a five-minute cadence.

```sh
printf '%s\n' '{"plan":864,"horizon":288}' | go run ./cmd/forecast-validation
```

For a forecast, send `samples` (past CPU cores or memory bytes), `step` in seconds, `resource` (`cpu` or `memory`) and `horizon` in steps. The adapter fixes the confidence level at 90%. Only historical inputs reach the engine. The Python evaluator owns the labels, baseline methods and external scores.

The deterministic fixture suite uses three declared seeds for steady, seasonal, bursty, nearly idle, skewed, startup, autoscaled, rolling-update and batch series. Its 486 proposals cover nine horizons and two resources. Fixture and regression results cannot establish real accuracy.

## Reproduce the historical control

Kapetanidou et al. published [ENACT telemetry](https://zenodo.org/records/18920397) under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Credit the authors, retain the source and license links, and describe transformations if redistributing the data or derivatives. See the [dataset paper](https://doi.org/10.1016/j.dib.2026.112734). Raw data is excluded from the source tree.

```sh
curl --fail --location --retry 3 \
  https://zenodo.org/api/records/18920397/files/pod_telemetry_pods_on.csv/content \
  --output "$out/pods.csv"
printf '%s  %s\n' 92b9a91bc12b17cf4fed27065294dc97e985874fb43691d823d5f0dda0ed9a8f \
  "$out/pods.csv" | sha256sum -c -
python3 -B "$runner" run --pods "$out/pods.csv" --rc15 \
  --output "$out/history" --run-id history
python3 -B "$runner" verify --output "$out/history" --run-id history
```

Keep the CSV at its recorded path for verification. A hash mismatch, missing history or changed reference score fails the run. Five Pods each supply 8,641 consecutive 30-second slots. The evaluator checks timestamp jitter, collapses duplicate slots by maximum, and aggregates the first 8,640 slots into 864 non-overlapping five-minute buckets. CPU is the mean node percentage and memory the maximum working set in MiB. The source lacks a time zone and the node capacity required to convert CPU into millicores. The evaluator preserves those limitations.

| RC15 historical control | Scored / proposed | Mean per-case WAPE | 90% coverage | Lower MAE from trailing 24-point mean |
| --- | ---: | ---: | ---: | ---: |
| CPU | 30 / 45 | 44.72% | 87.08% | 20 / 30 |
| Memory | 30 / 45 | 1.33% | 78.67% | 10 / 30 |

The control uses up to six disjoint final horizons per series with expanding historical prefixes, including only complete test periods. At 24 hours the trace supports one external period for each Pod and resource and too little history for selection. All longer proposals remain visible as exclusions. Never count repeated origins as new independent workloads.

## Capture and replay a live cohort

Use the local port forward and explicit namespaces appropriate to your lab. The following examples assume two namespaces and port 19791. Omit `--rc15` when the historical comparison is unavailable.

```sh
python3 -B "$runner" run --prometheus http://127.0.0.1:19791 \
  --namespace perf-apps --namespace perf-copy --rc15 \
  --output "$out/live" --run-id live
python3 -B "$runner" replay --input "$out/live" --source-id live --rc15 \
  --output "$out/replay" --run-id replay
python3 -B "$runner" verify --mode replay --output "$out/replay" --run-id replay
```

A replay reads only the designated run's `raw.json`, after checking the input manifest, file set, run ID, mode and digests. It uses the current candidate and records its source and binary hashes. Raw labels, UIDs, cgroup IDs and resource histories are private. Store the complete archive outside Git on restricted storage. Keep the original input and replay directories together. Verification rejects moved or stale input paths, extra files, mismatched versions and changed sources. The hashes detect drift. Archive the manifest digest separately if you need an independent integrity record.

The collector uses inclusive right endpoints on a UTC grid, reads original scrape timestamps in bounded requests and checks the server's retention setting. The lookback depends on the longest requested calibration and test span and available retention. Budget local memory and storage for all matching raw samples. A configured retention duration does not prove continuous data. Each live case reports the available contiguous suffix, observed slots, slots before the first scrape, gaps since then, exclusions and timing projections. A missing or retired runtime stays in the denominator. New runtime IDs and Pod UIDs start separate histories.

CPU uses counter increments per elapsed second in mCPU and records the greatest observed subinterval rate separately. Memory uses the bucket maximum in MiB. Long buckets never replace raw sizing evidence. Below one minute, the output samples a trailing 60-second window, so neighboring rates overlap. They are correlated. A 45-second freshness and inter-scrape limit applies at either boundary and within each window. There is no interpolation or backfill. Missing scrapes beyond tolerance, reset counters, invalid numbers and incomplete labels prevent a complete score. CFS throttling, no observed throttling and unavailable CFS evidence are separate populations. No observed throttling alone does not establish latent demand. The raw archive retains requests, limits, owners, restarts, HPA and replica observations, and available lifecycle, scheduling and OOM metrics. Its `unavailable` field identifies missing signals. Prometheus alone cannot reconstruct events that were never collected.

## Freeze a future block

```sh
python3 -B "$runner" freeze --prometheus http://127.0.0.1:19791 \
  --namespace perf-apps --namespace perf-copy --horizon 15m --rc15 \
  --output "$out/frozen" --run-id frozen
python3 -B "$runner" verify --mode freeze --output "$out/frozen" --run-id frozen
```

The declaration records an aligned start, immutable training cutoff, first and last target timestamps, and the publication deadline. Supply `--start` as aligned Unix seconds for a prescheduled block. The default start is at least three minutes ahead. The extra lead steps are forecast, recorded and excluded from the target score. A guard interval separates the latest publishable prediction from the earliest permitted raw target sample. A missed deadline invalidates the freeze. Do not rerun to cherry-pick another workload or favorable time.

Wait until the final target plus 45 seconds and keep the same Prometheus data source available. The score command verifies the frozen archive, evaluates only the original UIDs and runtime IDs, and retains all incomplete outcomes and abstentions. It never fits a model.

```sh
python3 -B "$runner" score --input "$out/frozen" --source-id frozen \
  --output "$out/scored" --run-id scored
python3 -B "$runner" verify --mode score --output "$out/scored" --run-id scored
```

## Read the history budget

Every run writes `plan.json` for the raw harness and production API. The table gives contiguous training points, excluding the external test. The printed plans additionally report alignment, warm-up, complete selection, calibration and evaluation folds, minimum durations and the first possible score under continuous collection. The CLI calculates API capacity. Run the HTTP package tests to exercise the actual API and its bounds.

```sh
go test -count=1 ./internal/httpapi
```

| Horizon | Harness cadence | Test points | First forecast | One selection fold | Calibration possible | API cadence |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| 15m | 15s | 60 | 60 | 180 | 480 | 15m |
| 30m | 30s | 60 | 60 | 180 | 480 | 15m |
| 1h | 1m | 60 | 60 | 180 | 480 | 15m |
| 6h | 5m | 72 | 72 | 216 | 576 | 5m |
| 12h | 5m | 144 | 144 | 432 | 1,152 | 5m |
| 24h | 5m | 288 | 288 | 864 | 2,304 | 5m |
| 7d | 1h | 168 | 168 | 504 | 1,344 | 1h |
| 30d | 24h | 30 | 48 | 90 | 240 | 24h |
| 90d | 24h | 90 | 90 | 270 | 720 | 24h |

At 24h, one 288-point training block plus one selection and one internal evaluation block consumes 864 samples. A further 288 untouched samples make 96 hours to the first selection-backed score. A calibration-capable prefix adds up to eight full blocks in total, including three selection, three calibration and one internal evaluation block. Including the external test takes 216 hours. Add UTC alignment and any missing history to both figures. Meeting this lower bound does not guarantee useful intervals.

The API permits up to 30 days of subdaily history and 180 days of daily history. On the stated grid, calibration exceeds the API window at 7d, 30d and 90d. At 90d even selection exceeds that window. A fallback projection carries no empirical long-horizon accuracy claim. The engine limits of 10,080 input samples and 2,160 forecast steps still apply.

## Interpret the outputs

- `manifest.json` and `manifest.sha256` bind the run, mode, time bounds, versions, source hashes and exact artifacts. `declaration.json` records the policy, methods, binary hashes and prospective boundaries. No capture, inferred filename or directory search substitutes for a registered input.
- `cases.json` lists proposals, disqualifications, units, sample sizes, origins, model choices and available fold counts. For paired comparisons the last value, trailing 24-point mean and median, seasonal naive, fixed intermittent-demand model and optional RC15 control receive the same historical prefix. A seasonal comparator without a complete period is unavailable.
- `summary.json` separates mean per-case WAPE from pooled absolute error divided by pooled demand. Zero demand leaves WAPE undefined. It reports MAE, RMSE, signed bias, peak misses, underprediction, coverage, interval width, 90% interval score, sample counts and abstention. It resamples independent workload groups with a fixed seed for descriptive 95% bounds when at least three groups exist. Replicas and repeated origins cannot supply additional independent groups.
- `forecast-gates.json` covers both resources across all nine horizons. The predeclared predictable groups are steady and seasonal. Both WAPE summaries must be strictly below 15% for CPU or 10% for memory. Nominal 90% coverage must land between 85% and 95%, inclusive. A mean interval width exceeding twice observed mean demand is excessive. The interval score penalizes misses by 20 times their distance outside the band.
- The evaluator withholds a passing verdict for missing labels, uncalibrated predictions, undefined WAPE, uncertain CPU throttling, fewer than ten independent workload groups or fewer than three disjoint external origins per case. A single prospective block cannot certify production readiness. Preserve consecutive independent freezes for a longer validation campaign. Retrospective and simulated scores remain separate.

Ordinary verification checks integrity and recomputes summary and gate decisions. To also require empirical forecast acceptance, run the following strict check. It exits nonzero for any missed or unsupported requirement.

```sh
python3 -B "$runner" verify --mode score --output "$out/scored" --run-id scored --require-ready
```

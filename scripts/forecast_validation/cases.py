"""Deterministic, historical and real sample cases for the shared evaluator."""
import collections
import csv
import datetime
import math
import random
import statistics as stats

from artifacts import check, digest, utc
from measure import evaluate, POLICY
from sampling import GRID, DAY, MAX_GAP, buckets, contiguous, populations, cfs_status

PODS_SHA = "92b9a91bc12b17cf4fed27065294dc97e985874fb43691d823d5f0dda0ed9a8f"
API_STEPS = {"15m": 900, "30m": 900, "1h": 900, "6h": 300, "12h": 300, "24h": 300,
             "7d": 3600, "30d": DAY, "90d": DAY}


def schedule(engine, name, epoch, api=False):
    duration, step = GRID[name]
    if api:
        step = API_STEPS[name]
    h = duration // step
    check(duration == h * step and 0 < h <= 2160, "unsupported horizon")
    if api:
        check(h <= {300: 288, 900: 168, 3600: 168, DAY: 90}[step], "unsupported API horizon")
    plan = engine.query(plan=0, horizon=h)
    warmup = math.ceil((epoch + max(step, 60)) / step) * step - epoch - step
    bounds = {}
    cap = min(plan["maxHistorySamples"], (180 if step == DAY else 30) * DAY // step + 1
              if api else plan["maxHistorySamples"])
    for key in ("Forecast", "Selection", "Calibration"):
        need = plan[f"minimum{key}Samples"]
        possible = 0 < need <= cap
        folds = engine.query(plan=need, horizon=h) if possible else None
        points = (need + h) if need else None
        bounds[key.lower()] = dict(
            train_points=need, external_points=h, possible=possible, folds=folds,
            api_query_seconds=max(2 * DAY, (need - 1) * step)
            if api and possible else None,
            history_seconds=need * step if need else None,
            total_seconds=warmup + points * step if need else None,
            earliest_utc=utc(epoch + warmup + points * step) if possible else None)
    return dict(horizon=name, seconds=duration, step_seconds=step, steps=h,
                path="api" if api else "harness", warmup_seconds=warmup, limits=plan,
                nominal_start=utc(epoch), maximum_input=cap, requirements=bounds)


def base(source, name, group, resource, horizon, step, *, percent=False):
    unit = "MiB" if resource == "memory" else "percent-of-node" if percent else "mCPU"
    check(GRID[horizon][0] % step == 0, "step does not divide horizon")
    return dict(source=source, workload=name, group=group, resource=resource, units=unit,
                horizon=horizon, step_seconds=step, steps=GRID[horizon][0] // step,
                scale=2**-20 if resource == "memory" else 1 if percent else 1000)


def historical(path, candidate, reference):
    check(digest(path) == PODS_SHA, "unexpected ENACT pod telemetry digest")
    pods = collections.defaultdict(list)
    with path.open(encoding="utf-8") as f:
        for row in csv.DictReader(f):
            pods[row["pod_name"]].append((datetime.datetime.fromisoformat(row["timestamp"]),
                                          float(row["CPU (%)"]), float(row["MEM (B)"])))
    for pod, rows in sorted(pods.items()):
        start = min(row[0] for row in rows)
        for idx, resource in enumerate(("cpu", "memory"), 1):
            slots = {}
            for row in rows:
                t = (row[0] - start).total_seconds()
                i = round(t / 30)
                check(abs(i * 30 - t) < 8 and math.isfinite(row[idx]) and row[idx] >= 0,
                      "bad ENACT alignment")
                slots[i] = max(row[idx], slots.get(i, 0.))
            check(set(slots) == set(range(8641)), "missing ENACT slots")
            agg = stats.fmean if resource == "cpu" else max
            factor = 1 if resource == "cpu" else 2**-20
            values = [agg(slots[i + j] for j in range(10)) * factor for i in range(0, 8640, 10)]
            for horizon in GRID:
                case = base("ENACT", pod, "other", resource, horizon, 300, percent=True)
                case.update(source_start=start.isoformat(), timezone="unspecified in source",
                            source_rows=len(rows), duplicate_slots=len(rows) - len(slots))
                if case["steps"] > 2160:
                    yield dict(case, samples=len(values), status="excluded",
                               reason="72h trace shorter than horizon; grid exceeds step bound")
                else:
                    yield evaluate(case, values, candidate, reference)


def synthetic(candidate, reference):
    for index, pattern in enumerate(POLICY["groups"][:9]):
        for resource in ("cpu", "memory"):
            for name, (duration, _) in GRID.items():
                step = API_STEPS[name]
                h = duration // step
                n = max(192, 12 * h)
                for seed in POLICY["seeds"]:
                    rng = random.Random(seed + index)
                    case = base("simulation", f"{pattern}-{seed}", pattern, resource, name, step)
                    values = []
                    for i in range(n):
                        cycle = 2 * math.pi * i * step / (DAY if step < DAY else 7 * DAY)
                        x = {"steady": 1, "seasonal": 1 + .3 * math.sin(cycle),
                             "bursty": .1 + 1.9 * (rng.random() < .09),
                             "nearly_idle": .03 * (rng.random() < .03),
                             "skewed": .3 + (i % 20 == 0) * .9,
                             "startup": .5 + math.exp(-i / 12),
                             "autoscaled": 1 / (1 + i // max(h, 12) % 3),
                             "rolling_update": .5 + .55 * (i > .75 * n),
                             "batch": .95 * (i % 48 < 8)}[pattern]
                        values.append(x * (500 if resource == "cpu" else 256) *
                                      (1 + rng.gauss(0, .035 if resource == "cpu" else .01)))
                    yield evaluate(case, values, candidate, reference, count=3)

def live(raw, plans, candidate, reference):
    """Propose both resources and all horizons for every observed identity."""
    for _, meta, signals in populations(raw):
        for resource in ("cpu", "memory"):
            raw_values = signals.get(resource, [])
            cache = {}
            for horizon, (_, step) in GRID.items():
                case = base("local", meta["workload"], meta["group"], resource, horizon, step)
                case.update(meta)
                h = case["steps"]
                # Fix the cutoff for every subject, including retired runtimes.
                # A stale series stays in the denominator and cannot masquerade
                # as a current live subject.
                end = raw["end"] // step * step
                if step not in cache:
                    cache[step] = buckets(raw_values, resource, step, end)
                series, peaks, reasons = cache[step]
                # At most six external blocks and the engine's input budget.
                values = contiguous(series, end, step, 10080 + h * 6)
                expected = max(0, (end - raw["start"] - max(step, 60)) // step + 1)
                first_raw = raw_values[0][0] if raw_values else end
                available = max(0, math.floor((end - first_raw - max(step, 60)) / step) + 1)
                prefix = min(10080, max(0, len(values) - h))
                plan = plans[horizon]
                future = {}
                for level, req in plan["requirements"].items():
                    needed = req["train_points"]
                    retained = bool(needed and raw["retention_seconds"] >=
                                    (needed + h) * step + max(60 - step, 0))
                    earliest = utc(end + (max(0, needed - len(values)) + h) * step
                                   + (max(60 - step, 0) if not values else 0))
                    active = bool(raw_values and not meta["attribution_error"]
                                  and raw["end"] - raw_values[-1][0] <= MAX_GAP)
                    future[level] = dict(
                        retention_sufficient=retained,
                        first_possible_utc=earliest if retained and req["possible"] and active else None,
                        conditional_utc=earliest if req["possible"] and active else None)
                periods = min(6, max(0, (len(values) - max(h, 48)) // h))
                start = end - periods * h * step
                case.update(
                    raw_points=len(raw_values), samples=len(values), aligned_end=utc(end),
                    first_raw=utc(raw_values[0][0]) if raw_values else None,
                    last_raw=utc(raw_values[-1][0]) if raw_values else None,
                    observed_slots=len(series), expected_slots=expected,
                    missing_slots=max(0, expected - len(series)), bucket_exclusions=reasons,
                    before_first_scrape=max(0, expected - available),
                    missing_since_start=max(0, available - len(series)),
                    maximum_observed_peak=max(peaks.values(), default=None),
                    continuous_seconds=len(values) * step, projections=future,
                    observation_width_seconds=max(60, step), overlapping_windows=step < 60,
                    latest_external_budget=candidate.query(plan=prefix, horizon=h),
                    cfs=cfs_status(signals, start, end) if resource == "cpu" else None)
                reason = meta["attribution_error"]
                if not raw_values:
                    reason = reason or "no raw observations for resource"
                elif end - raw_values[-1][0] > MAX_GAP:
                    reason = reason or "runtime stopped or last scrape stale"
                elif not future["forecast"]["retention_sufficient"]:
                    reason = reason or "retention shorter than minimum history and test"
                if reason:
                    yield dict(case, status="excluded", reason=reason)
                else:
                    yield evaluate(case, values, candidate, reference)

"""Scoring is deliberately independent of the Go engine's own backtest."""
import collections
import math
import random
import statistics as stats

from artifacts import check

POLICY = dict(
    version=1, forecast_level=.9, thresholds={"cpu": .15, "memory": .10},
    coverage=[.85, .95], maximum_relative_width=2.0,
    minimum_independent_workloads=10, demand_inference_requires="no_observed_throttling",
    minimum_external_origins=3, selection="engine history plan",
    interval_score="width + 20 times distance outside the 90% band",
    scoring="Retain every proposal. No outer test label or missing bucket is fitted or imputed.",
    holdout="Up to six disjoint final horizons per series. Only earlier values are forecast inputs.",
    groups=["steady", "bursty", "nearly_idle", "seasonal", "skewed", "startup",
            "rolling_update", "autoscaled", "batch", "quota", "growth", "gc",
            "other", "bounded_failure"],
    predictable=["steady", "seasonal"],
    minimum_window="No rollout claim from synthetic or previously inspected traces.",
    seeds=[63117, 81449, 93601], bootstrap=dict(seed=9779, draws=2000),
)


def baselines(values, h, step):
    past = values[-24:]
    out = {"last": [past[-1]] * h,
           "mean_24": [stats.fmean(past)] * h,
           "median_24": [stats.median(past)] * h}
    period = 86400 // step if step < 86400 else 7
    if len(values) >= period:
        out["seasonal_naive"] = [values[-period + i % period] for i in range(h)]
    # Syntetos–Boylan approximation to Croston, fixed alpha, no model tuning.
    amount = gap = previous = None
    for index, value in enumerate(values, start=1):
        if not value:
            continue
        if previous is None:
            amount, gap = value, index
        else:
            amount += .1 * (value - amount)
            gap += .1 * (index - previous - gap)
        previous = index
    out["intermittent"] = [0. if previous is None else .95 * amount / gap] * h
    return out


def metrics(actual, predicted, bands=None):
    check(len(actual) > 0 and len(actual) == len(predicted), "incomplete target horizon")
    check(all(math.isfinite(x) and x >= 0 for x in actual + predicted), "invalid forecast pair")
    errors = [p - y for y, p in zip(actual, predicted)]
    absolute = sum(abs(e) for e in errors)
    mass = sum(actual)
    result = dict(samples=len(actual), absolute_error=absolute, actual_sum=mass,
                  wape=absolute / mass if mass else None, mae=absolute / len(actual),
                  rmse=math.sqrt(stats.fmean(e * e for e in errors)), bias=stats.fmean(errors),
                  underprediction=stats.fmean(e < 0 for e in errors),
                  peak_miss=max(0., max(actual) - max(predicted)),
                  maximum_shortfall=max(0., -min(errors)))
    if bands is not None:
        check(len(bands) == len(actual), "incomplete prediction interval")
        widths, misses, outside = [], [], []
        for y, (lo, hi) in zip(actual, bands):
            check(math.isfinite(lo) and math.isfinite(hi) and 0 <= lo <= hi, "invalid band")
            widths.append(hi - lo)
            misses.append(max(0., lo - y, y - hi))
            outside.append(y > hi)
        result.update(coverage=stats.fmean(m == 0 for m in misses),
                      upper_miss_rate=stats.fmean(outside), width=stats.fmean(widths),
                      relative_width=sum(widths) / mass if mass else None,
                      interval_score=stats.fmean(w + 20 * m for w, m in zip(widths, misses)))
    return result


def issue(engine, past, h, step, resource, scale):
    # Match production inputs in cores or bytes, report in mCPU or MiB.
    # Historical percent-of-node CPU is never rescaled.
    answer = engine.query(samples=[x / scale for x in past], horizon=h, step=step, resource=resource)
    bands = [[b["lower"] * scale, b["upper"] * scale] for b in answer["confidenceIntervals"]]
    predicted = [x * scale for x in answer["predictions"]]
    check(len(predicted) == h == len(bands), "engine truncated horizon")
    return dict(engine=answer["modelVersion"], model=answer["model"],
                confidence=answer["confidence"], fallback=answer["fallbackUsed"],
                warning=answer["warning"], reasons=answer.get("fallbackReasons"),
                calibration=answer.get("calibration"),
                folds=answer["validation"].get("historyPlan"),
                predicted=predicted, bands=bands)


def score_origins(origins):
    # Compare a baseline only if it covered the exact same held-out observations.
    names = set.intersection(*(set(o["predictions"]) for o in origins))
    actual = [v for o in origins for v in o["actual"]]
    out = {}
    for key in sorted(names):
        prediction = [v for o in origins for v in o["predictions"][key]]
        bands = None
        if key in origins[0]["bands"]:
            bands = [b for o in origins for b in o["bands"][key]]
        out[key] = metrics(actual, prediction, bands)
        out[key]["peak_miss"] = stats.fmean(
            max(0., max(o["actual"]) - max(o["predictions"][key])) for o in origins)
    return out


def evaluate(case, values, candidate, reference=None, count=6):
    h, step = case["steps"], case["step_seconds"]
    n = min(count, (len(values) - max(h, 48)) // h)
    case["samples"] = len(values)
    if n < 1:
        return dict(case, status="excluded", reason="insufficient contiguous history")
    origins, details = [], []
    for i in range(n, 0, -1):
        offset = len(values) - i * h
        prefix = values[:offset][-10080:]
        estimates = baselines(prefix, h, step)
        bands = {}
        detail = dict(cut=offset, training_points=len(prefix))
        for key, engine in (("candidate", candidate), ("rc15", reference)):
            if engine is None:
                continue
            fit = issue(engine, prefix, h, step, case["resource"], case["scale"])
            estimates[key] = fit.pop("predicted")
            bands[key] = fit.pop("bands")
            detail[key] = fit
        # Reveal the next block only after all methods have returned.
        actual = values[offset:offset+h]
        origins.append(dict(actual=actual, predictions=estimates, bands=bands))
        details.append(detail)
    return dict(case, status="scored", origins=details, scores=score_origins(origins))

def average(items):
    xs = [x for x in items if x is not None]
    return stats.fmean(xs) if xs else None


def clustered(rows, field):
    clusters = collections.defaultdict(list)
    for case in rows:
        value = case["scores"]["candidate"][field]
        if value is not None:
            clusters[case["workload"]].append(value)
    means = [stats.fmean(clusters[k]) for k in sorted(clusters)]
    result = dict(independent_groups=len(means), mean=average(means), ci95=None)
    if len(means) >= 3:
        rng = random.Random(POLICY["bootstrap"]["seed"])
        samples = sorted(stats.fmean(rng.choices(means, k=len(means))) for _ in range(2000))
        result["ci95"] = [samples[49], samples[1949]]
    return result


def summarize(rows):
    scored = [x for x in rows if x["status"] == "scored"]
    reasons = collections.Counter(x["reason"] for x in rows if x["status"] != "scored")
    origins = [o["candidate"] for x in scored for o in x["origins"]]
    result = dict(proposed=len(rows), scored=len(scored), exclusions=dict(reasons),
                  abstention_rate=(len(rows) - len(scored)) / len(rows) if rows else None,
                  origins=len(origins), low_confidence=sum(o["confidence"] <= .30 for o in origins),
                  fallback=sum(o["fallback"] for o in origins),
                  calibrated=sum(bool((o.get("calibration") or {}).get("calibrated")) for o in origins))
    if not scored:
        return dict(result, verdict="INSUFFICIENT EVIDENCE")
    result["metrics"] = {}
    for key in sorted(set().union(*(x["scores"] for x in scored))):
        paired = [x["scores"] for x in scored if key in x["scores"]]
        records = [x[key] for x in paired]
        mass = sum(x["actual_sum"] for x in records)
        means = {k: average(x[k] for x in records) for k in records[0] if k not in
                 ("actual_sum", "absolute_error", "samples")}
        result["metrics"][key] = dict(
            cases=len(paired), samples=sum(x["samples"] for x in records),
            defined_wape=sum(x["wape"] is not None for x in records), mean_per_case=means,
            pooled_wape=sum(x["absolute_error"] for x in records) / mass if mass else None,
            lower_mae_than_candidate=sum(x[key]["mae"] < x["candidate"]["mae"] for x in paired),
            lower_mae_than_rc15=sum(x[key]["mae"] < x["rc15"]["mae"] for x in paired)
            if all("rc15" in x for x in paired) else None,
            paired_candidate_mae=stats.fmean(x["candidate"]["mae"] for x in paired))
    result["uncertainty"] = {k: clustered(scored, k) for k in ("wape", "coverage")}
    m = result["metrics"]["candidate"]
    x = m["mean_per_case"]
    misses = []
    if any(z is not None and z >= POLICY["thresholds"][scored[0]["resource"]]
           for z in (x["wape"], m["pooled_wape"])):
        misses.append("WAPE target missed")
    if not POLICY["coverage"][0] <= x["coverage"] <= POLICY["coverage"][1]:
        misses.append("interval coverage outside target")
    if x["relative_width"] is not None and x["relative_width"] > POLICY["maximum_relative_width"]:
        misses.append("intervals excessively wide")
    weak = (len(scored) != len(rows) or result["calibrated"] < len(origins)
            or result["uncertainty"]["wape"]["independent_groups"] < POLICY["minimum_independent_workloads"]
            or any(len(x["origins"]) < POLICY["minimum_external_origins"] for x in scored)
            or m["defined_wape"] < len(scored) or scored[0]["source"] != "prospective"
            or any(x["group"] not in POLICY["predictable"] for x in scored)
            or any(x["resource"] == "cpu" and x.get("cfs") != POLICY["demand_inference_requires"]
                   for x in scored))
    return dict(result, missed_targets=misses, sufficient_evidence=not weak,
                verdict="FAIL" if misses else "INSUFFICIENT EVIDENCE" if weak else "PASS")


def report(cases):
    grouped = collections.defaultdict(list)
    for c in cases:
        name = "/".join([c["source"], c["resource"], c["units"]])
        grouped[name + "/all"].append(c)
        grouped[name + "/" + c["horizon"]].append(c)
        grouped[name + "/group/" + c["group"]].append(c)
        if c["group"] in POLICY["predictable"]:
            grouped[name + "/predictable"].append(c)
            grouped[name + "/predictable/" + c["horizon"]].append(c)
        if "cfs" in c and c["resource"] == "cpu":
            grouped[name + "/" + c["cfs"]].append(c)
            if c["group"] in POLICY["predictable"]:
                grouped[name + "/predictable/" + c["cfs"]].append(c)
    return {key: summarize(rows) for key, rows in sorted(grouped.items())}


def check_control(cases):
    """The pinned historical trace is an executable regression contract."""
    expected = {"cpu": (.44718897324870654, .8708333333333333, 20),
                "memory": (.013338804502955437, .7866628086419754, 10)}
    for resource, (wape, coverage, wins) in expected.items():
        rows = [c for c in cases if c["source"] == "ENACT" and c["resource"] == resource]
        result = summarize(rows)
        check((result["proposed"], result["scored"]) == (45, 30),
              f"RC15 {resource}: proposal or score count changed")
        old = result["metrics"]["rc15"]["mean_per_case"]
        check(math.isclose(old["wape"], wape, abs_tol=1e-10)
              and math.isclose(old["coverage"], coverage, abs_tol=1e-10)
              and result["metrics"]["mean_24"]["lower_mae_than_rc15"] == wins,
              f"RC15 {resource}: historical control mismatch")


def assessment(summary, horizons):
    """A successful capture or replay must never imply that a release passed."""
    items = {}
    for resource, unit in (("cpu", "mCPU"), ("memory", "MiB")):
        for horizon in horizons:
            key = f"prospective/{resource}/{unit}/predictable/{horizon}"
            item = summary.get(key, {})
            items[key] = dict(verdict=item.get("verdict", "INSUFFICIENT EVIDENCE"),
                              scored=item.get("scored", 0), proposed=item.get("proposed", 0),
                              missed_targets=item.get("missed_targets", []))
    verdicts = {item["verdict"] for item in items.values()}
    return dict(verdict="FAIL" if "FAIL" in verdicts else
                "PASS" if verdicts == {"PASS"} else "INSUFFICIENT EVIDENCE", horizons=items)

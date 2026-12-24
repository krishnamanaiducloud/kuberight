"""Freeze predictions before reading the aligned future observations."""
import datetime
import time

from artifacts import check, utc
from cases import base
from measure import baselines, issue, score_origins
from sampling import GRID, MAX_GAP, buckets, contiguous, populations, cfs_status


def boundaries(cut, start, horizon):
    seconds, step = GRID[horizon]
    check(cut % step == start % step == 0 and start > cut, "unaligned holdout")
    # A 15s output uses a trailing minute. Reserve a full scrape tolerance
    # before its left edge, including the sample before the counter window.
    deadline = start + step - max(step, 60) - MAX_GAP
    steps = (start - cut + seconds) // step
    check(steps <= 2160 and cut < deadline, "insufficient lead or unsupported step count")
    return dict(cut=cut, start=start, end=start + seconds, horizon=horizon,
                step=step, issue_deadline=deadline, forecast_steps=steps,
                cut_utc=utc(cut), first_target=utc(start + step), last_target=utc(start + seconds),
                must_issue_before=utc(deadline))


def freeze(raw, split, candidate, reference):
    end = split["cut"]
    check(raw["end"] == end, "future observation in training archive")
    step, length = split["step"], split["forecast_steps"]
    for key, meta, signals in populations(raw):
        for resource in ("cpu", "memory"):
            series, _, failures = buckets(signals.get(resource, []), resource, step, end)
            past = contiguous(series, end, step)
            case = base("prospective", meta["workload"], meta["group"], resource,
                        split["horizon"], step)
            case.update(meta, identity=list(key), samples=len(past), bucket_exclusions=failures,
                        training_end=utc(end), forecast_steps=length,
                        lead_steps=length - case["steps"],
                        history_plan=candidate.query(plan=len(past), horizon=length))
            why = meta["attribution_error"]
            if len(past) < case["history_plan"]["minimumForecastSamples"]:
                why = why or "insufficient continuous history including lead time"
            if why:
                yield dict(case, status="excluded", reason=why)
                continue
            estimates = baselines(past, length, step)
            detail = dict(cut=len(past), training_points=len(past))
            bands = {}
            for name, engine in (("candidate", candidate), ("rc15", reference)):
                if engine is not None:
                    fit = issue(engine, past, length, step, resource, case["scale"])
                    estimates[name] = fit.pop("predicted")
                    bands[name] = fit.pop("bands")
                    detail[name] = fit
            yield dict(case, status="frozen", predictions=estimates, bands=bands, origins=[detail])


def confirm_freeze(archive, split):
    issued = datetime.datetime.fromisoformat(archive.meta["completed"]).timestamp()
    check(issued < split["issue_deadline"], "missed freeze deadline")
    check(time.time() >= split["end"] + MAX_GAP, "future horizon is not complete yet")


def score(rows, raw, split):
    start, end, step = split["start"], split["end"], split["step"]
    check(raw["end"] == end and raw["start"] >= split["issue_deadline"],
          "outcome window overlaps forecast generation or is incomplete")
    subjects = {key: (meta, signals) for key, meta, signals in populations(raw)}
    for row in rows:
        if row["status"] != "frozen":
            yield row
            continue
        case = row.copy()
        identity = tuple(case["identity"])
        meta, signals = subjects.get(identity, ({}, {}))
        resource = row["resource"]
        values, peaks, missing = buckets(signals.get(resource, []), resource, step, end)
        times = range(start + step, end + 1, step)
        check(len(times) == row["steps"], "unexpected target count")
        case.update(target_slots=len(times), target_start=utc(start + step), target_end=utc(end),
                    missing_slots=sum(t not in values for t in times),
                    target_exclusions=missing,
                    cfs=cfs_status(signals, start, end) if resource == "cpu" else None)
        if not meta or meta["attribution_error"] or case["missing_slots"]:
            yield dict(case, status="excluded", reason=meta.get("attribution_error")
                       or ("incomplete target horizon" if meta else "runtime changed or missing"))
            continue
        h = case["steps"]
        result = dict(actual=[values[t] for t in times],
                      predictions={k: v[-h:] for k, v in case.pop("predictions").items()},
                      bands={k: v[-h:] for k, v in case.pop("bands").items()})
        yield dict(case, status="scored", scores=score_origins([result]),
                   maximum_observed_peak=max(peaks[t] for t in times))

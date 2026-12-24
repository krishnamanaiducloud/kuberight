#!/usr/bin/env python3
"""Reconcile KubeRight dry-run decisions against native cAdvisor and KSM samples."""
import argparse
import csv
import gzip
import hashlib
import json
import math
import re
from collections import defaultdict
from pathlib import Path

import raw


def quantity(text, resource):
    """Canonical K8s resource quantities, returned as cores or bytes."""
    if text is None:
        return None
    m = re.fullmatch(r"([0-9.]+)([numkKMGTPE]i?)?", str(text))
    if not m:
        raise ValueError(f"unsupported {resource} quantity {text!r}")
    powers = {"n": 1e-9, "u": 1e-6, "m": .001, "": 1, "k": 1000, "K": 1000}
    for i, unit in enumerate("KMGTPE", 1):
        powers[unit] = 1000 ** i
        powers[unit + "i"] = 1024 ** i
    return float(m[1]) * powers[m[2] or ""]


def restart_evidence(families, start, end, created, left):
    counters = [s.points(left, end) for s in families[raw.COUNTER]]
    counters = [p for p in counters if p]
    new = created is not None and start <= created <= end
    count, problem = None, None
    if len(counters) != 1:
        problem = "restart_counter_missing_or_ambiguous"
    else:
        values = [v for _, v in counters[0]]
        if any(not v.is_integer() or v < 0 for v in values) or values != sorted(values):
            problem = "restart_counter_reset_or_invalid"
        elif not new and len(values) < 2:
            problem = "restart_baseline_unobserved"
        else:
            count = int(values[-1] - (0 if new else values[0]))

    def gauge(name):
        return {t: v for s in families[name] for t, v in s.points(left, end)}

    timestamps, codes = gauge(raw.FINISHED), gauge(raw.EXIT)
    ooms, clean, ambiguous = set(), set(), set()
    for s in families[raw.REASON]:
        reason = s.labels["reason"]
        for t, v in s.points(left, end):
            if v <= 0:
                continue
            when = timestamps.get(t)
            if when is None:
                ambiguous.add("termination_timestamp_missing")
            elif start <= when <= end:
                if reason == "OOMKilled":
                    ooms.add(when)
                elif reason == "Completed" and codes.get(t) == 0:
                    clean.add(when)
                else:
                    ambiguous.add("unclassified_exit")
    if any(s.labels["reason"] != "Completed" and any(v > 0 for _, v in s.points(left, end))
           for s in families[raw.TERMINAL]):
        ambiguous.add("unclassified_terminal_exit")
    # Distinct observed timestamps can prove lower bounds. They cannot, by
    # themselves, establish a restart baseline or explain unseen restarts.
    if count is None or count != len(ooms | clean) or ooms & clean:
        ambiguous.add("unmatched_restart_history")
    if problem:
        ambiguous.add(problem)
    return count, len(ooms), not ambiguous, sorted(ambiguous)


def cfs(families, at):
    def pairs(name):
        result = {}
        for series in families[name]:
            points = series.points(at - raw.RATE, at)
            if points:
                result[series.pair()] = points
        return result

    n, d = pairs(raw.THROTTLED), pairs(raw.PERIOD)
    paired = positive = mismatch = False
    for key in n.keys() | d.keys():
        x, y = n.get(key, []), d.get(key, [])
        if [t for t, _ in x] != [t for t, _ in y]:
            mismatch = True
        elif len(y) >= 2:
            paired = True
            # Positive CFS periods are required somewhere. A reset to zero
            # with no subsequent increase does not establish a denominator.
            positive |= any(b > a or (b < a and b > 0)
                            for (_, a), (_, b) in zip(y, y[1:]))
    return paired, positive, mismatch


def resource_evidence(item, families, source, running, reasons):
    evidence = {}
    for field in ("requests", "limits"):
        for resource in ("cpu", "memory"):
            target = quantity(item["resources"].get(field, {}).get(resource), resource)
            name = field + "_" + resource + ("_cores" if resource == "cpu" else "_bytes")
            gauges = [s for s in families["kube_pod_container_resource_" + field]
                      if s.labels["resource"] == resource]
            values = []
            matched = 0
            for t in running:
                seen = {source.gauge(s, t) for s in gauges} - {None}
                values.extend(seen)
                if ((target is None and not seen)
                        or (target is not None and len(seen) == 1 and math.isclose(next(iter(seen)), target))):
                    matched += 1
            evidence[name + "_spec"] = target
            evidence[name + "_observed"] = "|".join(map(str, sorted(set(values))))
            evidence[name + "_matching_steps"] = matched
            if matched != len(running):
                reasons.append("ksm_" + name + "_missing_or_changed")
    return evidence


def replica(source, item, key, steps, start, end, left, observation, event):
    pod, uid = key
    families = defaultdict(list)
    reasons = []
    rejected, ambiguous = 0, False
    rows = source.by_pod[item["namespace"], pod]
    for s in rows:
        if s.labels.get("container", item["container"]) != item["container"]:
            continue
        family = s.labels["__name__"]
        if s.uid() != uid:
            if not s.uid() and family.startswith("container_"):
                ambiguous = True
            else:
                rejected += 1
                continue
        families[family].append(s)
    if rejected:
        reasons.append("other_uid_series_excluded")
    if ambiguous:
        reasons.append("cadvisor_identity_from_ksm_only")

    def gauge(name, t):
        return max((v for s in families[name] if (v := source.gauge(s, t)) is not None), default=None)

    def created(t):
        return gauge("kube_pod_created", t) or gauge("kube_pod_start_time", t)

    def owner(t):
        if not uid or (created(t) or 0) < raw.epoch(item["created"]):
            return False
        owners = [s for s in rows if s.labels["__name__"] == "kube_pod_owner"
                  and source.owned(item, s, t)]
        return {s.uid() for s in owners} == {uid}

    owned = [t for t in steps if owner(t)]
    running = [t for t in owned if gauge("kube_pod_status_phase", t) == 1]
    expected = len(running)
    if not owned:
        reasons.append("controller_uid_history_missing")
    if not expected:
        reasons.append("no_observed_running_steps")
    if not observation:
        reasons.append("missing_api_observation")
    if not event:
        reasons.append("missing_api_event_record")

    def seen(kind, t, span, need):
        return any(b - a >= need for s in families[kind] for a, b in [s.span(t - span, t)])

    cpu = sum(seen(raw.CPU, t, raw.RATE, 2) for t in running)
    mem = sum(seen(raw.MEMORY, t, raw.STEP, 1) for t in running)
    pairs = [cfs(families, t) for t in running]
    paired = sum(x for x, _, _ in pairs)
    positive = sum(y for _, y, _ in pairs)
    mismatches = sum(z for _, _, z in pairs)
    complete = positive > 0 and paired == expected and not mismatches
    capped = "cpu" in item["resources"].get("limits", {})
    if cpu < expected:
        reasons.append("cpu_rate_needs_two_native_samples")
    if mem < expected:
        reasons.append("working_set_missing_native_15s_sample")
    if not capped:
        reasons.append("no_cpu_limit")
    elif paired < expected:
        reasons.append("cfs_rate_pair_missing")
    if capped and not positive:
        reasons.append("no_positive_cfs_periods")
    if mismatches:
        reasons.append("cfs_counter_samples_unpaired")
    if event.get("throttlingAvailable") and not complete:
        reasons.append("api_cfs_unsupported_by_running_samples")
    if observation and observation["runningSamples"] != expected:
        reasons.append("api_running_samples_differ")
    created_at = created(owned[0]) if owned else None
    restarts, kills, known, issues = restart_evidence(families, start, end, created_at, left)
    if not owned:
        known, restarts = False, None
    reasons.extend(issues)
    if event.get("oomAvailable") and (not known or kills != event.get("oomKills")):
        reasons.append("api_oom_unsupported_by_raw_history")
    if event.get("restartsAvailable") and restarts != event.get("restarts"):
        reasons.append("api_restarts_unsupported_by_raw_history")
    resources = resource_evidence(item, families, source, running, reasons)

    result = dict(pod=pod, uid=uid, live=observation.get("live"), phase=observation.get("phase"),
                  uid_steps=len(owned), running_steps=expected, cpu_steps=cpu, working_set_steps=mem,
                  cfs_required=capped, cfs_paired_steps=paired, cfs_positive_steps=positive,
                  cfs_mismatch_steps=mismatches, cfs_complete=complete,
                  restart_delta=restarts, oom_lower_bound=kills, oom_classified=known,
                  api_running_steps=observation.get("runningSamples"),
                  api_cpu_steps=observation.get("cpuSamples"), api_memory_steps=observation.get("memorySamples"),
                  api_cfs=event.get("throttlingAvailable"), api_cfs_ratio=event.get("throttlingRatio"),
                  api_restart_known=event.get("restartsAvailable"), api_restart_delta=event.get("restarts"),
                  api_oom=event.get("oomAvailable"), api_oom_kills=event.get("oomKills"))
    for name, family in (("cpu", raw.CPU), ("working_set", raw.MEMORY), ("periods", raw.PERIOD),
                         ("throttled", raw.THROTTLED), ("restarts", raw.COUNTER), ("oom_events", raw.OOM)):
        result[name + "_raw_samples"] = sum(len(s.points(left, end)) for s in families[family])
    result.update(resources)
    result["diagnostics"] = "|".join(reasons)
    return result


def targets(source, start, end):
    rows = []
    for (job, host), s in sorted(source.targets.items()):
        points = s.points(start, end)
        successes = [t for t, v in points if v == 1]
        bounds = [start, *successes, end]
        gap = max(b - a for a, b in zip(bounds, bounds[1:]))
        rows.append(dict(job=job, instance=host, successful_scrapes=len(successes),
                         failed_scrapes=len(points) - len(successes),
                         max_gap_seconds=round(gap, 3)))
    return rows


def assess(source, case):
    item, criticality, http, result = case
    row = {k: item[k] for k in raw.IDENTITY}
    row.update(workload_uid=item["uid"], criticality=criticality, http=http,
               expected_replicas=item["replicas"])
    if not result:
        return dict(row, status="decision_unavailable", diagnostics="missing_or_failed_api_request"), [], []

    rec = result["recommendation"]
    assessment, proof = rec["assessment"], rec["provenance"]
    end = raw.epoch(proof["observationEnd"])
    requested = end - 3600
    start = max(requested, raw.epoch(item["created"]))
    left = start - int(start > requested)
    steps = range((left // raw.STEP + 1) * raw.STEP, end + 1, raw.STEP)
    coverage = result["replicaCoverage"]
    events = result["events"]
    observed = {(s["pod"], s["uid"]): s for s in (coverage.get("observations") or [])}
    attributed = {(s["pod"], s["uid"]): s for s in (events.get("replicas") or [])}
    # Include identities missed by the application as well as identities
    # present only in its live inventory or event result.
    keys = observed.keys() | attributed.keys()
    for s in source.owners[item["namespace"]]:
        labels = s.labels
        if any(source.owned(item, s, t) for t in steps):
            keys.add((labels["pod"], labels.get("uid", "")))

    row.update(status=assessment["status"], status_reasons=" | ".join(assessment.get("statusReasons") or []),
               query_fingerprint=proof["queryFingerprint"], end=proof["observationEnd"],
               first_observation=proof["observationStart"], requested_steps=3600 // raw.STEP,
               workload_steps=len(steps), api_coverage_complete=coverage["complete"],
               api_identity_coverage=coverage["identityCoverage"], api_cfs=events["throttlingAvailable"],
               api_oom=events["oomAvailable"], api_restarts=events["available"])
    replicas = []
    for key in sorted(keys):
        signals = replica(source, item, key, steps, start, end, left,
                          observed.get(key, {}), attributed.get(key, {}))
        replicas.append({**row, **signals})
    diagnostics = {d for r in replicas for d in r["diagnostics"].split("|") if d}
    if not keys:
        diagnostics.add("no_observed_replica_uid")
    if start > requested:
        diagnostics.add("workload_younger_than_window")
    if coverage.get("missingReplicas", 0):
        diagnostics.add("expected_replica_missing")
    scrapes = targets(source, requested, end)
    if not scrapes:
        diagnostics.add("up_metrics_unavailable")
    for target in scrapes:
        if target["max_gap_seconds"] > 2 * raw.STEP or target["failed_scrapes"]:
            diagnostics.add(target["job"] + "_scrape_gap_or_failure")
    row["replicas_observed"] = len(replicas)
    row["uids_attributed"] = sum(r["uid_steps"] > 0 for r in replicas)
    row["expected_replica_steps_if_fixed"] = (len(steps) * item["replicas"]
                                              if item["kind"] not in ("Job", "CronJob")
                                              and not coverage.get("scalingEvents") else None)
    for name in ("uid_steps", "running_steps", "cpu_steps", "working_set_steps",
                 "cfs_paired_steps", "cfs_positive_steps", "cfs_mismatch_steps"):
        row[name] = sum(r[name] for r in replicas)
    for name in ("requests_cpu_cores", "limits_cpu_cores", "requests_memory_bytes", "limits_memory_bytes"):
        row[name + "_spec"] = quantity(item["resources"].get(name.split("_")[0], {}).get(name.split("_")[1]),
                                         name.split("_")[1])
        row[name + "_matching_steps"] = sum(r[name + "_matching_steps"] for r in replicas)
    row.update(cfs_required="cpu" in item["resources"].get("limits", {}),
               cfs_complete=bool(replicas) and all(r["cfs_complete"] for r in replicas),
               oom_classified=bool(replicas) and all(r["oom_classified"] for r in replicas),
               restart_delta=(sum(r["restart_delta"] for r in replicas) if replicas and all(
                   r["restart_delta"] is not None for r in replicas) else None),
               oom_lower_bound=sum(r["oom_lower_bound"] for r in replicas) if replicas else None,
               diagnostics="|".join(sorted(diagnostics)))
    return row, replicas, [dict(workload=item["workload"], **s) for s in scrapes]


def write_table(path, rows):
    fields = list(dict.fromkeys(k for r in rows for k in r))
    with path.open("x", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=fields)
        writer.writeheader()
        writer.writerows(rows)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--decisions", type=Path, required=True)
    p.add_argument("--out", type=Path, required=True)
    inputs = p.add_mutually_exclusive_group(required=True)
    inputs.add_argument("--prometheus", help="explicit loopback Prometheus URL")
    inputs.add_argument("--replay", type=Path, help="previous samples.json.gz")
    args = p.parse_args()
    cases, digest = raw.read_decisions(args.decisions)
    if args.replay:
        with gzip.open(args.replay, "rt", encoding="utf-8") as handle:
            capture = json.load(handle)
        if capture["decisions_sha256"] != digest:
            p.error("replay belongs to different decisions")
    else:
        capture = raw.collect(args.prometheus, cases, digest)

    source = raw.Source(capture)
    workloads, pods, scrape_rows = [], [], []
    for case in cases:
        workload, replicas, scrapes = assess(source, case)
        workloads.append(workload)
        pods.extend(replicas)
        scrape_rows.extend(scrapes)
    args.out.mkdir(mode=0o700, parents=True, exist_ok=False)
    if not args.replay:
        with gzip.open(args.out / "samples.json.gz", "xt", compresslevel=3, encoding="utf-8") as handle:
            json.dump(capture, handle, separators=(",", ":"), allow_nan=False)
    write_table(args.out / "workloads.csv", workloads)
    write_table(args.out / "replicas.csv", pods)
    write_table(args.out / "scrapes.csv", scrape_rows)
    summary = dict(decisions_sha256=digest, workloads=len(workloads), replicas=len(pods),
                   missing_decisions=[r["workload"] for r in workloads if r["status"] == "decision_unavailable"],
                   statuses={status: sum(r["status"] == status for r in workloads)
                             for status in sorted({r["status"] for r in workloads})},
                   unsupported_flags=[r["workload"] for r in workloads
                                      if "unsupported_by" in r["diagnostics"]],
                   sha256={path.name: hashlib.sha256(path.read_bytes()).hexdigest()
                           for path in sorted(args.out.iterdir())})
    (args.out / "summary.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(summary))
    if summary["missing_decisions"] or summary["unsupported_flags"]:
        raise SystemExit(1)


if __name__ == "__main__":
    main()

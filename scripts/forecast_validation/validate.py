#!/usr/bin/env python3
"""Offline replay and prospective forecast measurement. See docs/forecast-validation.md."""
import argparse
import contextlib
import datetime
from pathlib import Path
import sys
import time

from artifacts import Archive, BASELINE, Engine, check, digest
from cases import historical, live, schedule, synthetic, PODS_SHA
from holdouts import boundaries, confirm_freeze, freeze, score
from measure import POLICY, assessment, check_control, report
from sampling import GRID, MAX_GAP, capture


def arguments():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("run", "replay", "verify", "freeze", "score"))
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--require-ready", action="store_true",
                        help="fail unless all real forecast gates pass (verify only)")
    parser.add_argument("--run-id", required=True)
    parser.add_argument("--mode", choices=("run", "replay", "freeze", "score"), default="run",
                        help="expected archive type (verify only)")
    parser.add_argument("--prometheus", help="loopback Prometheus URL")
    parser.add_argument("--namespace", dest="namespaces", action="append")
    parser.add_argument("--pods", type=Path, help="pinned 72h ENACT file (run only)")
    parser.add_argument("--rc15", action="store_true", help="also build the exact historical control")
    parser.add_argument("--input", type=Path, help="exact source archive for replay or score")
    parser.add_argument("--source-id", help="expected original run ID, required with --input")
    parser.add_argument("--horizon", choices=GRID, default="15m", help="prospective target length")
    parser.add_argument("--start", type=int, help="UTC epoch aligned holdout start (freeze only)")
    args = parser.parse_args()
    check(not args.require_ready or args.command == "verify", "--require-ready requires verify")
    if args.command in ("replay", "score"):
        check(args.input and args.source_id, "explicit --input and --source-id required")
        check(args.source_id != args.run_id, "use a new run ID")
    else:
        check(not args.input and not args.source_id, "unexpected source archive")
    check(not args.pods or args.command == "run", "historical data accepted only on run")
    check(not args.start or args.command == "freeze", "--start is for prospective forecasts")
    check(args.command in ("run", "freeze") or not (args.prometheus or args.namespaces),
          "unexpected live source")
    check(bool(args.prometheus) == bool(args.namespaces), "supply URL and namespaces together")
    check(args.command != "freeze" or args.prometheus, "live data required for freeze")
    check(args.command not in ("score", "verify") or not args.rc15, "cannot fit on test labels")
    return args


def plans(engine, epoch):
    return {key: {name: schedule(engine, name, epoch, api) for name in GRID}
            for key, api in (("harness", False), ("api", True))}


def print_plan(plan, cases):
    print("First scores assume continuous collection and adequate retention. See cases for gaps.")
    for route, by_horizon in plan.items():
        for name, row in by_horizon.items():
            req = row["requirements"]
            print(f'{route} {name}: {row["steps"]} x {row["step_seconds"]}s, '
                  f'warmup={row["warmup_seconds"]}s, input cap={row["maximum_input"]}')
            for key, entry in req.items():
                f = entry["folds"]
                folds = ("unavailable" if not f else
                         f'{f["selectionFolds"]}/{f["calibrationFolds"]}/{f["evaluationFolds"]}')
                print(f'  {key}: train={entry["train_points"]} ({entry["history_seconds"]}s) '
                      f'selection/calibration/evaluation={folds}, '
                      f'first full score={entry["earliest_utc"] or "unsupported"}')
            if route == "harness":
                group = [c for c in cases if c["horizon"] == name and c["source"] == "local"]
                if group:
                    observed = [c["samples"] for c in group]
                    print(f'  local: {len(group)} cases, contiguous={min(observed)}..{max(observed)}, '
                          f'missing={sum(c["missing_slots"] for c in group)}, '
                          f'external periods={sum(len(c.get("origins", [])) for c in group)}')


def summarize(archive, cases):
    archive.save("cases.json", cases)
    summary = report(cases)
    archive.save("summary.json", summary)
    archive.save("forecast-gates.json", assessment(summary, GRID))
    for name, item in summary.items():
        if name.endswith(("/all", "/predictable")):
            print(f'{name}: {item["scored"]}/{item["proposed"]} {item["verdict"]}')


def source(args, archive, mode):
    parent = Archive(args.input, args.source_id, mode).verify(same_source=mode == "freeze")
    archive.meta["source"] = dict(path=str(parent.path), run_id=args.source_id, mode=mode,
                                  sha256=digest(parent.path / "manifest.json"))
    return parent


def score_frozen(args, archive):
    parent = source(args, archive, "freeze")
    declaration = parent.load("declaration.json")
    check(declaration["policy"] == POLICY, "scoring policy changed after freeze")
    split = declaration["split"]
    confirm_freeze(parent, split)
    plan = parent.load("plan.json")
    archive.save("declaration.json", declaration)
    archive.save("plan.json", plan)
    outcome = capture(declaration["endpoint"], declaration["namespaces"], split["end"],
                      split["end"] - split["issue_deadline"])
    archive.meta.update(utc_start=outcome["utc_start"], utc_end=outcome["utc_end"])
    archive.save("raw.json", outcome)
    cases = list(score(parent.load("cases.json"), outcome, split))
    summarize(archive, cases)
    return cases, plan

def generate(args, archive, engine, reference):
    split = None
    raw = None
    declaration = dict(policy=POLICY, endpoint=args.prometheus, namespaces=args.namespaces,
                       baseline=BASELINE if reference else None,
                       candidate_binary_sha256=engine.exe_digest,
                       control_binary_sha256=reference.exe_digest if reference else None)
    step = GRID[args.horizon][1] if args.command == "freeze" else 15
    end = (int(time.time()) - 15) // step * step
    if args.command == "replay":
        parent = source(args, archive, "run")
        raw = parent.load("raw.json")
        end = raw["end"]
        declaration.update(endpoint=raw["endpoint"], namespaces=raw["namespaces"])
    if args.command == "freeze":
        start = args.start or ((int(time.time()) + 180) // step + 1) * step
        split = boundaries(end, start, args.horizon)
        check(time.time() < split["issue_deadline"], "choose a future holdout")
        declaration["split"] = split
    if args.pods:
        archive.meta["external"] = dict(
            path=str(args.pods.resolve()), sha256=PODS_SHA, license="CC BY 4.0",
            source="https://zenodo.org/records/18920397", name="pod_telemetry_pods_on.csv")
    archive.save("declaration.json", declaration)
    plan = plans(engine, end)
    requirements = [level["total_seconds"] for row in plan["harness"].values()
                    for level in row["requirements"].values() if level["possible"]]
    if args.prometheus:
        # One additional interval covers the left scrape and UTC alignment.
        required = max(requirements) + max(d for _, d in GRID.values()) + MAX_GAP
        if split:
            required = 10080 * step + max(60, step) + MAX_GAP
        raw = capture(args.prometheus, args.namespaces, end, required)
    if raw:
        archive.meta.update(live=True, utc_start=raw["utc_start"], utc_end=raw["utc_end"])
        archive.save("raw.json", raw)
        # Plans below assume continuous collection from the first observed
        # sample. Cases additionally report gaps and per-runtime projections.
        first = min(row["values"][0][0] for group in raw["series"].values() for row in group
                    if row["values"])
        plan = plans(engine, int(first) + 1)
    archive.save("plan.json", plan)
    if split:
        cases = list(freeze(raw, split, engine, reference))
        archive.save("cases.json", cases)
        check(time.time() < split["issue_deadline"], "missed issue deadline; discard run")
        print(f'Frozen {sum(x["status"] == "frozen" for x in cases)}/{len(cases)}, '
              f'target {split["first_target"]} through {split["last_target"]}.')
    else:
        cases = [] if args.command == "replay" else list(synthetic(engine, reference))
        if args.pods:
            cases.extend(historical(args.pods, engine, reference))
            if reference:
                check_control(cases)
                archive.meta["rc15_control_reproduced"] = True
        if raw:
            cases.extend(live(raw, plan["harness"], engine, reference))
        summarize(archive, cases)
    return cases, plan


def main():
    args = arguments()
    if args.command == "verify":
        archive = Archive(args.output, args.run_id, args.mode).verify()
        if args.mode != "freeze":
            summary = report(archive.load("cases.json"))
            check(summary == archive.load("summary.json"), "summary does not match cases")
            gates = assessment(summary, GRID)
            check(gates == archive.load("forecast-gates.json"), "gate decisions do not match cases")
            print("Prospective forecast readiness", gates["verdict"])
            check(not args.require_ready or gates["verdict"] == "PASS", "forecast gates did not pass")
        else:
            check(not args.require_ready, "an unscored freeze cannot pass forecast gates")
        print("Verified", args.run_id, args.mode)
        return
    archive = Archive(args.output, args.run_id, args.command)
    archive.create()
    archive.meta.update(live=False)
    if args.command == "score":
        archive.meta.update(live=True)
        cases, plan = score_frozen(args, archive)
    else:
        with Engine() as engine, (Engine(old=True) if args.rc15 else contextlib.nullcontext()) as old:
            cases, plan = generate(args, archive, engine, old)
    archive.finalize()
    archive.verify()
    if args.command == "freeze":
        deadline = archive.load("declaration.json")["split"]["issue_deadline"]
        check(datetime.datetime.fromisoformat(archive.meta["completed"]).timestamp() < deadline,
              "missed issue deadline; discard run")
    print_plan(plan, cases)
    print("Verified", args.command, args.run_id, archive.path / "manifest.json")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, KeyError) as error:
        sys.exit(f"Forecast validation failed: {error}")

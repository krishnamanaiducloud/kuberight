"""Self-contained evaluator tests. No kubeconfig, cluster or external data."""
import copy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from artifacts import Archive, Engine
from cases import base, schedule
from holdouts import boundaries, freeze, score
from measure import baselines, evaluate, metrics, report, score_origins
from sampling import GRID, buckets, capture, cfs_status, contiguous, duration, populations


UID = "01234567-89ab-cdef-1234-0123456789ab"


def telemetry(start, end, runtime="a"):
    """A fake namespace and identifiers. A fixed 250 mCPU counter and a memory spike."""
    labels = dict(namespace="fixture", pod="rc16-steady-123", container="worker")
    runtime_labels = dict(labels, id=f"/pod{UID.replace('-', '_')}.slice/{runtime}")
    rows = dict(cpu=[], memory=[], requests=[], limits=[], restarts=[], periods=[], throttled=[], oom=[])
    rows["requests"].append(dict(metric=dict(labels, uid=UID), values=[[start, "1"]]))
    for signal, series in (
        ("cpu", [[i, str(.25*i)] for i in range(start, end + 1, 15)]),
        ("memory", [[i, str((64 if i != start + 30 else 512) * 2**20)]
                    for i in range(start, end + 1, 15)]),
        ("periods", [[i, str(i)] for i in range(start, end + 1, 15)]),
        ("throttled", [[i, "0"] for i in range(start, end + 1, 15)]),
    ):
        rows[signal].append(dict(metric=runtime_labels, values=series))
    return dict(series=rows, start=start, end=end)


class InputContracts(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.directory = Path(temp.name)
        archive = Archive(self.directory, "fixture", "replay")
        archive.create()
        for name in ("declaration", "plan", "cases", "summary", "raw", "forecast-gates"):
            archive.save(name + ".json", {"key": 17})
        archive.finalize()
        self.archive = archive.verify()

    def test_stale_input_never_reads_neighbor(self):
        (self.directory / "raw.json").write_text("{}")
        with self.assertRaisesRegex(ValueError, "stale input"):
            self.archive.verify()
        (self.directory / "raw.json").unlink()
        (self.directory / "live.json").write_text(json.dumps({"stale": True}))
        with self.assertRaisesRegex(ValueError, "missing or untracked"):
            self.archive.verify()

    def test_mismatched_run_mode_or_manifest(self):
        for name, mode in (("older", "replay"), ("fixture", "run")):
            with self.assertRaisesRegex(ValueError, "wrong run"):
                Archive(self.directory, name, mode).verify()
        with self.assertRaisesRegex(ValueError, "output already contains"):
            self.archive.create()
        (self.directory / "manifest.json").write_text("{}")
        with self.assertRaisesRegex(ValueError, "manifest digest"):
            self.archive.verify()

    def test_changed_engine_rejected(self):
        with patch("artifacts.fingerprint", return_value={"engine": "changed"}):
            with self.assertRaisesRegex(ValueError, "evaluator changed"):
                self.archive.verify()

    def test_retention_and_no_future_collection(self):
        self.assertEqual(duration("1d12h30m"), 131400)
        with self.assertRaises(ValueError):
            duration("unbounded")
        with self.assertRaises(ValueError):
            capture("http://example.invalid:9090", ["fixture"], 3000, 3600)
        times = []

        def fake(local, endpoint, **params):
            if endpoint == "status/flags":
                return {"storage.tsdb.retention.time": "13h"}
            times.append(params["time"])
            return {"resultType": "matrix", "result": [
                {"metric": {"namespace": "fixture"}, "values": [[params["time"], "1"]]}]}

        with patch("sampling.request", side_effect=fake):
            raw = capture("http://127.0.0.1:9090", ["fixture"], 100000, 86400)
        self.assertEqual(raw["retention_shortfall_seconds"], 11*3600)
        self.assertEqual(set(times), {96400, 100000})

    def test_runtime_boundaries(self):
        raw = telemetry(0, 120)
        other = telemetry(135, 240, "b")
        for key in ("cpu", "memory"):
            raw["series"][key] += other["series"][key]
        rows = list(populations(raw))
        self.assertEqual(len(rows), 2)
        self.assertEqual(rows[0][0][3], UID)
        self.assertNotEqual(rows[0][0][-1], rows[1][0][-1])
        raw["series"]["requests"][0]["metric"]["uid"] = "unrelated"
        self.assertTrue(all(row[1]["attribution_error"] for row in populations(raw)))

    def test_complete_buckets_preserve_peak_and_fail_closed(self):
        _, _, series = next(populations(telemetry(0, 600)))
        memory, peaks, _ = buckets(series["memory"], "memory", 300, 600)
        self.assertEqual(memory, {300: 512., 600: 64.})
        self.assertEqual(peaks, memory)
        cpu = series["cpu"]
        self.assertEqual(buckets(cpu, "cpu", 300, 300)[0], {300: 250.})
        self.assertEqual(buckets(cpu, "cpu", 300, 299)[0], {})
        with self.assertRaises(ValueError):
            buckets(cpu + cpu[-1:], "cpu", 300, 600)
        cpu[22][1] = "0"
        values, _, reasons = buckets(cpu, "cpu", 300, 600)
        self.assertEqual(reasons, {"counter_reset": 1})
        self.assertEqual(contiguous(values, 600, 300), [])
        self.assertEqual(buckets(cpu[:3] + cpu[10:], "cpu", 300, 600)[2]["scrape_gap"], 1)
        cpu[22][1] = "NaN"
        self.assertIn("invalid_value", buckets(cpu, "cpu", 300, 600)[2])

    def test_throttle_evidence(self):
        _, _, raw = next(populations(telemetry(0, 180)))
        self.assertEqual(cfs_status(raw, 0, 180), "no_observed_throttling")
        raw["throttled"][-1][1] = "1"
        self.assertEqual(cfs_status(raw, 0, 180), "throttled")
        self.assertEqual(cfs_status({}, 0, 180), "unknown")

class EvaluatorContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.engine = Engine()

    @classmethod
    def tearDownClass(cls):
        cls.engine.__exit__(None, None, None)

    def test_every_horizon_and_api_cap(self):
        for api in (False, True):
            for horizon, (seconds, _) in GRID.items():
                plan = schedule(self.engine, horizon, 0, api)
                self.assertEqual(plan["steps"] * plan["step_seconds"], seconds)
                self.assertLessEqual(plan["steps"], plan["limits"]["maxHorizonSteps"])
            day = schedule(self.engine, "24h", 0, api)["requirements"]
            self.assertEqual(day["selection"]["total_seconds"], 96*3600)
            self.assertEqual(day["calibration"]["total_seconds"], 216*3600)
            self.assertEqual(day["selection"]["folds"]["calibrationFolds"], 0)
            self.assertEqual(day["calibration"]["folds"]["calibrationFolds"], 3)
        month = schedule(self.engine, "30d", 0, True)["requirements"]
        self.assertFalse(month["calibration"]["possible"])
        self.assertFalse(schedule(self.engine, "90d", 0, True)["requirements"]["selection"]["possible"])

    def test_zero_demand_and_penalties(self):
        self.assertIsNone(metrics([0.], [1.])["wape"])
        x = metrics([3., 7.], [3., 3.], [[2., 4.], [2., 4.]])
        self.assertEqual(x["interval_score"], 32.)
        self.assertEqual(x["coverage"], .5)
        self.assertEqual(x["bias"], -2.)
        self.assertEqual(x["peak_miss"], 4.)
        with self.assertRaises(ValueError):
            metrics([2.], [1.], [[4., 3.]])
        with self.assertRaises(ValueError):
            metrics([1., 2.], [1.])
        self.assertEqual(baselines([0.] * 50, 1, 3600)["intermittent"], [0.])

    def test_paired_origins_only_and_distinct_wape(self):
        pairs = [dict(actual=[y], predictions={"candidate": [2.], "last": [3.]},
                      bands={"candidate": [[1., 3.]]}) for y in (1., 9.)]
        pairs[1]["predictions"]["unpaired"] = [9.]
        self.assertNotIn("unpaired", score_origins(pairs))
        cases = [dict(source="simulation", resource="cpu", units="mCPU", group="steady",
                      horizon="15m", workload=str(i), status="scored",
                      scores=score_origins([pair]), origins=[dict(candidate=dict(
                          confidence=.1, fallback=True, calibration=None))])
                 for i, pair in enumerate(pairs)]
        result = report(cases)["simulation/cpu/mCPU/all"]
        self.assertEqual(result["metrics"]["candidate"]["pooled_wape"], .8)
        self.assertAlmostEqual(result["metrics"]["candidate"]["mean_per_case"]["wape"], 8/9)
        self.assertNotEqual(result["verdict"], "PASS")

    def test_training_does_not_receive_holdout(self):
        prefix = [250.] * 60
        case = base("simulation", "redacted", "steady", "cpu", "15m", 15)
        with patch.object(self.engine, "query", wraps=self.engine.query) as observed:
            result = evaluate(case, prefix + [1e6] * 60, self.engine)
        self.assertEqual(observed.call_args.kwargs["samples"], [.25] * 60)
        self.assertEqual(result["origins"][0]["cut"], 60)
        self.assertEqual(result["scores"]["candidate"]["samples"], 60)

    def test_frozen_outcomes_need_matching_identity_and_all_targets(self):
        split = boundaries(1800, 1980, "15m")
        training = telemetry(0, split["cut"])
        frozen = list(freeze(training, split, self.engine, None))
        self.assertTrue(all(row["status"] == "frozen" for row in frozen))
        saved = copy.deepcopy(frozen)
        actual = telemetry(split["issue_deadline"], split["end"])
        measured = list(score(frozen, actual, split))
        self.assertEqual(frozen, saved)
        self.assertTrue(all(c["status"] == "scored" for c in measured))
        self.assertTrue(all(c["scores"]["candidate"]["samples"] == 60 for c in measured))
        other = telemetry(split["issue_deadline"], split["end"], runtime="different")
        self.assertTrue(all(c["status"] == "excluded" for c in score(frozen, other, split)))
        del actual["series"]["cpu"][0]["values"][10:15]
        self.assertGreater(next(score(frozen, actual, split))["missing_slots"], 0)
        with self.assertRaises(ValueError):
            boundaries(1800, 1845, "15m")


if __name__ == "__main__":
    unittest.main()

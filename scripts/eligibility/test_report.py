import json
import tempfile
import unittest
from collections import defaultdict
from pathlib import Path

import raw
import report


def row(name, samples, **labels):
    return dict(metric={"__name__": name, **labels}, values=samples)


def series(name, samples, **labels):
    return raw.Series(row(name, samples, **labels))


class NativeEvidence(unittest.TestCase):
    def test_left_open_range_ignores_nonfinite_samples(self):
        s = series(raw.MEMORY, [(15, "100"), (22, "NaN"), (30, "200")])
        self.assertEqual(s.points(15, 30), [(30, 200)])
        self.assertEqual(s.points(30, 45), [])

    def test_explicit_cgroup_uid_and_stale_label(self):
        uid = "12345678-1234-1234-1234-123456789012"
        path = "/kubelet-burstable-pod" + uid.replace("-", "_") + ".slice/container"
        self.assertEqual(series(raw.CPU, [], id=path).uid(), uid)
        self.assertEqual(series(raw.CPU, [], id=path, uid="other").uid(), "conflicting-uid")

    def test_ksm_gauge_disappears_on_next_scrape(self):
        labels = dict(job="ksm", instance="a")
        source = raw.Source(dict(series=[row("up", [(10, 1), (15, 1)], **labels)]))
        s = series("kube_pod_owner", [(10, 1)], **labels)
        self.assertEqual(source.gauge(s, 14), 1)
        self.assertIsNone(source.gauge(s, 15))

    def test_restart_coverage_and_ambiguous_exit(self):
        f = defaultdict(list)
        f[raw.COUNTER] = [series(raw.COUNTER, [(5, 0), (15, 1)])]
        f[raw.REASON] = [series(raw.REASON, [(15, 1)], reason="Error")]
        f[raw.EXIT] = [series(raw.EXIT, [(15, 137)])]
        f[raw.FINISHED] = [series(raw.FINISHED, [(15, 12)])]

        def evidence():
            return report.restart_evidence(f, 0, 20, -5, 0)[:3]

        self.assertEqual(evidence(), (1, 0, False))
        f[raw.REASON] = [series(raw.REASON, [(15, 1)], reason="OOMKilled")]
        self.assertEqual(evidence(), (1, 1, True))
        f[raw.COUNTER] = [series(raw.COUNTER, [(5, 0), (15, 2)])]
        self.assertEqual(evidence(), (2, 1, False))
        f[raw.COUNTER] = [series(raw.COUNTER, [(5, 2), (15, 1)])]
        self.assertEqual(evidence(), (None, 1, False))
        f[raw.COUNTER] = [series(raw.COUNTER, [(15, 1)])]
        self.assertEqual(evidence(), (None, 1, False))
        self.assertEqual(report.restart_evidence(f, 0, 20, 2, 0)[:3], (1, 1, True))

    def test_cfs_pairs_must_share_labels_and_native_timestamps(self):
        f = defaultdict(list)
        f[raw.THROTTLED] = [series(raw.THROTTLED, [(2, 0), (8, 0)], id="A")]
        self.assertEqual(report.cfs(f, 10), (False, False, True))
        for samples, tag, expected in (
            ([(2, 100), (8, 100)], "A", (True, False, False)),
            ([(2, 100), (8, 101)], "A", (True, True, False)),
            ([(2, 100), (8, 101)], "B", (False, False, True)),
            ([(2, 100), (7, 101)], "A", (False, False, True)),
        ):
            f[raw.PERIOD] = [series(raw.PERIOD, samples, id=tag)]
            self.assertEqual(report.cfs(f, 10), expected)

    def test_off_phase_samples_cannot_backfill_running_coverage(self):
        same = dict(namespace="ns", uid="u", pod="p")
        points = [(15, 1), (30, 1), (45, 1)]
        data = [
            row("kube_pod_owner", points, owner_is_controller="true",
                owner_kind="StatefulSet", owner_name="w", **same),
            row("kube_pod_created", points, **same),
            row("kube_pod_status_phase", [(15, 1), (30, 0), (45, 0)], **same),
            row(raw.PERIOD, [(31, 10), (40, 15)], **same),
            row(raw.THROTTLED, [(31, 0), (40, 1)], **same),
            row(raw.CPU, [(1, 0), (14, 1)], **{**same, "uid": "old"}),
            row(raw.COUNTER, [(15, 0), (30, 0)], **same),
        ]
        source = raw.Source(dict(series=data))
        item = dict(namespace="ns", kind="StatefulSet", workload="w", container="c",
                    created="1970-01-01T00:00:01Z", resources={"limits": {"cpu": "100m"}})
        r = report.replica(source, item, ("p", "u"), [15, 30, 45], 1, 45, 0,
                           {"runningSamples": 1}, {"throttlingAvailable": True})
        self.assertEqual(r["running_steps"], 1)
        self.assertEqual(r["cpu_steps"], 0)
        self.assertFalse(r["cfs_complete"])
        self.assertIn("api_cfs_unsupported", r["diagnostics"])
        self.assertIn("ksm_limits_cpu_cores_missing", r["diagnostics"])

    def test_inventory_mismatch_and_failed_decisions(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder)
            item = dict(namespace="ns", kind="Deployment", workload="d", container="c", uid="u", replicas=1)
            (path / "inventory.json").write_text(json.dumps([item]))
            cases, _ = raw.read_decisions(path)
            workload, pods, _ = report.assess(None, cases[0])
            self.assertEqual(workload["status"], "decision_unavailable")
            self.assertEqual(pods, [])
            (path / "d.json").write_text(json.dumps({"request": {**item, "namespace": "other"}}))
            with self.assertRaisesRegex(ValueError, "disagree"):
                raw.read_decisions(path)

    def test_resource_conversion_and_unsafe_endpoint(self):
        self.assertEqual(report.quantity("400m", "cpu"), .4)
        self.assertEqual(report.quantity("128Mi", "memory"), 134217728)
        self.assertIsNone(report.quantity(None, "cpu"))
        for url in ("http://10.1.2.3:9090", "http://127.0.0.1:9090/other",
                    "http://user:pass@127.0.0.1:9090"):
            with self.assertRaises(ValueError):
                raw.collect(url, [], "untrusted")


if __name__ == "__main__":
    unittest.main()

"""Small offline regression tests for the local validation runner."""
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("validator", Path(__file__).with_name("validate-product.py"))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class LocalValidationTests(unittest.TestCase):
    def validate(self, kind, data):
        return runner.validate(kind, json.dumps(data), "", Path("."), Path("."))[0]

    def test_no_discovery_or_incomplete_report_fails(self):
        for kind, data in [("vitest", {"success": True, "numTotalTests": 0, "numPassedTests": 0, "testResults": []}),
                           ("playwright", {}), ("audit", {"metadata": {"dependencies": {"total": 0}}})]:
            with self.subTest(kind=kind), self.assertRaises((ValueError, KeyError)):
                self.validate(kind, data)

    def test_skipped_or_incomplete_go_packages_fail(self):
        for end in ("skip", "pass"):
            events = [{"Package": "p", "Action": "start"}, {"Package": "p", "Action": end, "Test": "T"}]
            if end == "skip":
                events.append({"Package": "p", "Action": "pass"})
            with self.assertRaises(ValueError):
                runner.validate("go", "\n".join(map(json.dumps, events)), "", Path("."), Path("."))

    def test_rejects_missing_mobile_or_unexpected_skip(self):
        test = {"projectName": "desktop-chromium", "results": [{"status": "passed"}], "expectedStatus": "passed"}
        report = {"errors": [], "stats": {"flaky": 0, "unexpected": 0, "skipped": 0, "expected": 1},
                  "suites": [{"specs": [{"tests": [test]}]}]}
        with self.assertRaises(ValueError):
            self.validate("playwright", report)
        report["suites"][0]["specs"][0]["tests"].append(dict(test, projectName="mobile-chromium"))
        report["stats"]["expected"] = 2
        self.assertEqual(self.validate("playwright", report), 2)
        report["stats"]["skipped"] = 1
        with self.assertRaises(ValueError):
            self.validate("playwright", report)

    def test_timeout_terminates_process(self):
        code, _, _ = runner.run([sys.executable, "-c", "import time; time.sleep(10)"], Path.cwd(), runner.clean_env(), 0.2)
        self.assertEqual(code, 124)

    def test_no_ambient_credentials_or_remote_targets(self):
        with patch.dict(runner.os.environ, {"KUBERIGHT_TEST_DATABASE_URL": "UNSAFE", "GH_TOKEN": "UNSAFE",
                                             "KUBECONFIG": "UNSAFE", "DOCKER_HOST": "UNSAFE",
                                             "KUBERIGHT_E2E_SERVER_COMMAND": "UNSAFE"}):
            self.assertNotIn("UNSAFE", runner.clean_env().values())
        self.assertNotIn("sensitive", runner.redact("Authorization: Bearer sensitive\npostgres://user:sensitive@db"))
        with patch.object(runner.http.client, "HTTPConnection") as connection:
            connection.return_value.getresponse.return_value.status = 302
            with self.assertRaises(ValueError):
                runner.probe_registry()
            connection.assert_called_once_with("127.0.0.1", 5000, timeout=5)
            connection.return_value.request.assert_called_once_with("GET", "/v2/")

    def test_checkpoint_rejects_changed_inputs_or_corrupt_evidence(self):
        with tempfile.TemporaryDirectory() as tmp:
            state = Path(tmp)
            log = state / "step.log"
            log.write_text("verified")
            report = state / "result.json"
            command = {"kind": "check", "argv": ["git", "--version"], "cwd": ".", "validated": True,
                       "exit_code": 0, "evidence": {log.name: runner.file_hash(log)}}
            runner.write_json(report, {"fingerprint": "same", "status": "passed", "commands": [command]})
            entry = {"fingerprint": "same", "status": "passed", "sha256": runner.file_hash(report), "report": report.name}
            checks = [("check", ".", ["git", "--version"])]
            self.assertTrue(runner.reusable(entry, "same", state, checks))
            self.assertFalse(runner.reusable(entry, "same", state, [("check", ".", ["git", "status"])]))
            self.assertFalse(runner.reusable(entry, "changed", state, checks))
            log.write_text("changed")
            self.assertFalse(runner.reusable(entry, "same", state, checks))
            log.unlink()
            self.assertFalse(runner.reusable(entry, "same", state, checks))
            report.write_text("{}")
            self.assertFalse(runner.reusable(entry, "same", state, checks))

    def test_fingerprint_changes_when_source_changes(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(runner, "ROOT", Path(tmp)), \
                patch.object(runner.subprocess, "check_output", side_effect=[b"abcd", b"fixture\0"] * 2):
            path = Path(tmp) / "fixture"
            path.write_text("one")
            original = runner.snapshot()
            path.write_text("two")
            self.assertNotEqual(original["source"], runner.snapshot()["source"])

    def test_disk_failure_is_not_a_pass(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(runner.shutil, "disk_usage") as usage:
            usage.return_value.free = 0
            result = runner.execute("api", Path(tmp) / "run", {}, {}, "test", 1)
            self.assertEqual(result["status"], "failed")
            self.assertEqual(result["commands"], [])


if __name__ == "__main__":
    unittest.main()

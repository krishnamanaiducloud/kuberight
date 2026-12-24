"""Offline release guard regressions. No registry, Git or cluster access."""
import hashlib
import io
import json
import sys
import tarfile
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).parent))
import release


APP = "0.1.0-rc.14"
CHART = APP + ".2"


class LocalReleaseTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def command(self, *args):
        with patch.object(sys, "argv", ["release.py", *args]), \
                patch.object(release, "version_data", return_value=(APP, CHART)), \
                patch.object(release, "run", side_effect=AssertionError("unexpected shell command")), \
                patch.object(release.registry_probe, "probe", side_effect=AssertionError("unexpected probe")), \
                redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            release.main()

    def test_positive_revision_only(self):
        metadata = f'apiVersion: v2\nname: kuberight\nappVersion: "{APP}"\nversion: '
        for revision in (".1", ".2", ".123"):
            self.assertEqual(release.chart_versions(metadata + APP + revision), (APP, APP + revision))
        for version in (APP, APP + ".0", APP + ".01", APP + ".-1", CHART + ".1",
                        "0.1.0-rc.15.2", CHART + "\nversion: " + CHART):
            with self.subTest(version=version), self.assertRaises(ValueError):
                release.chart_versions(metadata + version)

    def test_offline_actions(self):
        self.command("--dry-run", "--app-version", APP, "--chart-version", CHART)
        with patch.object(release, "verify_local") as check:
            self.command("--verify-local", str(self.root))
            check.assert_called_once_with(self.root, APP, CHART)
        for option in ("--app-version", "--chart-version"):
            with self.assertRaises(ValueError):
                self.command("--dry-run", option, "other")
        for args in (("--dry-run", "--publish"), ("--verify-local", ".", "--resume"), ("--pub",)):
            with self.assertRaises(SystemExit):
                self.command(*args)

    def test_file_checks_are_exhaustive(self):
        data = self.root / "file"
        data.write_bytes(b"tested")
        sums = self.root / "SHA256SUMS"
        line = hashlib.sha256(data.read_bytes()).hexdigest() + "  file\n"
        sums.write_text(line)
        self.assertEqual(set(release.check_files(self.root)), {"file"})
        for bad in ("", "nonsense", line * 2, line.replace("file", "../file"),
                    line.replace("file", "C:\\file"), line.replace("file", "/file")):
            sums.write_text(bad)
            with self.assertRaises(ValueError):
                release.check_files(self.root)
        sums.write_text(line)
        data.write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "checksum mismatch"):
            release.check_files(self.root)
        (self.root / "extra").touch()
        with self.assertRaisesRegex(ValueError, "cover exactly"):
            release.check_files(self.root)

    def test_unsafe_archive_members_and_blob_corruption(self):
        for name, kind in (("../outside", tarfile.REGTYPE), ("link", tarfile.SYMTYPE),
                           ("blobs/sha256/" + "0" * 64, tarfile.REGTYPE)):
            with self.subTest(name=name):
                buf = io.BytesIO()
                with tarfile.open(fileobj=buf, mode="w") as archive:
                    member = tarfile.TarInfo(name)
                    member.type = kind
                    archive.addfile(member)
                buf.seek(0)
                with tarfile.open(fileobj=buf) as archive, self.assertRaises(ValueError):
                    release.check_image(archive, APP, {})

    def test_inventory_identity_and_findings(self):
        security = self.root / "security"
        security.mkdir()
        target = {"manifestDigest": "sha256:expected", "imageID": "config"}
        packages = [{"name": "test"}]
        reports = {"syft": {"artifacts": packages, "source": {"metadata": target}},
                   "grype": {"matches": [], "source": {"target": target}},
                   "spdx": {"packages": [{"name": "image", "versionInfo": "sha256:expected"}]},
                   "trivy": {"Metadata": {"ImageID": "config"}, "Results": [{"Packages": packages}]}}
        for name, report in reports.items():
            (security / f"amd64.{name}.json").write_text(json.dumps(report))
        release.check_inventory(self.root, "amd64", "expected", "config")
        with self.assertRaises(ValueError):
            release.check_inventory(self.root, "amd64", "wrong", "config")
        for name, field, bad in (("grype", "matches", [{}]), ("syft", "artifacts", []),
                                 ("spdx", "packages", []), ("spdx", "packages", packages),
                                 ("trivy", "Results", []),
                                 ("trivy", "Results", [{"Packages": packages, "Vulnerabilities": [{}]}])):
            path = security / f"amd64.{name}.json"
            path.write_text(json.dumps({**reports[name], field: bad}))
            with self.subTest(name=name), self.assertRaises(ValueError):
                release.check_inventory(self.root, "amd64", "expected", "config")
            path.write_text(json.dumps(reports[name]))


if __name__ == "__main__":
    unittest.main()

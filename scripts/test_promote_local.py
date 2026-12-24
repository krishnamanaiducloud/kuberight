"""No network or shell access needed. Exercise the promotion state machine in memory."""
import importlib.util
import io
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("promote", Path(__file__).with_name("promote-local.py"))
p = importlib.util.module_from_spec(spec)
spec.loader.exec_module(p)
APP, VERSION = "0.1.0-rc.14", "0.1.0-rc.14.2"


def desc(raw, media):
    return {"mediaType": media, "digest": p.digest(raw), "size": len(raw)}


class Lab:
    def __init__(self):
        config = json.dumps({"name": "kuberight", "version": VERSION, "appVersion": APP}).encode()
        tgz = b"exact packaged chart"
        self.chart = json.dumps({"schemaVersion": 2, "config": desc(config, p.CONFIG),
                                 "layers": [desc(tgz, p.CHART)]}).encode()
        self.release = (APP, VERSION, b"index", {p.digest(b"child"): b"child"},
                        {p.digest(b"layer"): b"layer"}, tgz, p.digest(self.chart))
        self.data = {p.SOURCE + "manifests/" + p.digest(self.chart): self.chart,
                     p.SOURCE + "blobs/" + p.digest(config): config}
        self.writes = []
        self.disconnect = False

    def request(self, method, path, body=None, headers=None):
        if method == "GET":
            return self.data.get(path)
        assert path.startswith(p.DEST)
        if method == "POST":
            return path + "abc-123?_state=example"
        if "uploads/" in path:
            path = p.DEST + "blobs/" + path.split("digest=")[1]
        else:
            assert headers["If-None-Match"] == "*"
        assert path not in self.data
        self.writes.append(path)
        self.data[path] = body
        if self.disconnect and path.endswith("/" + APP):
            self.disconnect = False
            raise ConnectionResetError()


class PromotionTests(unittest.TestCase):
    def setUp(self):
        self.lab = Lab()

    def test_offline_by_default(self):
        with patch.object(p, "inputs", return_value=self.lab.release), patch.object(p, "Registry") as registry, \
                patch.object(sys, "argv", ["promote", "--image", "test", "--chart", "test",
                                         "--image-digest", "test", "--chart-digest", "test"]), \
                patch("sys.stdout", new_callable=io.StringIO):
            self.assertEqual(p.main(), 0)
            registry.assert_not_called()

    def test_interrupted_resume_and_repeat(self):
        state = p.run(self.lab, self.lab.release, True)
        self.assertEqual(state["chart_state"], "interrupted")
        self.assertNotIn(p.DEST + "manifests/" + VERSION, self.lab.data)
        resumed = p.run(self.lab, self.lab.release)
        self.assertEqual((resumed["image_state"], resumed["chart_state"]), ("identical", "created"))
        count = len(self.lab.writes)
        self.assertEqual(p.run(self.lab, self.lab.release)["chart_state"], "identical")
        self.assertEqual(len(self.lab.writes), count)

    def test_both_tags_preflight_before_any_write(self):
        for tag in (APP, VERSION):
            registry = Lab()
            registry.data[p.DEST + "manifests/" + tag] = b"different"
            with self.assertRaisesRegex(ValueError, "overwrite"):
                p.run(registry, registry.release)
            self.assertEqual(registry.writes, [])

    def test_chart_only_recovers_missing_image(self):
        self.lab.data[p.DEST + "manifests/" + VERSION] = self.lab.chart
        state = p.run(self.lab, self.lab.release)
        self.assertEqual((state["image_state"], state["chart_state"]), ("created", "identical"))

    def test_accepted_write_lost_response(self):
        self.lab.disconnect = True
        with patch.object(p.time, "sleep"):
            self.assertEqual(p.run(self.lab, self.lab.release)["image_state"], "identical")
        self.assertEqual(self.lab.writes.count(p.DEST + "manifests/" + APP), 1)

    def test_corrupted_package_or_blob_fails_closed(self):
        with self.assertRaises(ValueError):
            p.run(self.lab, (*self.lab.release[:5], b"changed", self.lab.release[-1]))
        self.lab.data[p.DEST + "blobs/" + p.digest(b"layer")] = b"broken"
        with self.assertRaisesRegex(ValueError, "readback"):
            p.run(self.lab, self.lab.release)
        self.assertEqual(self.lab.writes, [])

    def test_upload_location_pinned(self):
        state = p.DEST + "blobs/uploads/abc-123?_state=example%3D%3D"
        self.assertEqual(p.upload_path(state, p.digest(b"x")), state + "&digest=" + p.digest(b"x"))
        for ut in ("https://example.invalid" + p.DEST + "blobs/uploads/x", "/v2/ha/kuberight/blobs/uploads/x",
                   p.DEST + "blobs/uploads/../../helm", p.DEST + "blobs/uploads/x?digest=invalid"):
            with self.assertRaises(ValueError):
                p.upload_path(ut, p.digest(b"x"))

    def test_private_auth_requires_tls_and_secret_pipe(self):
        with self.assertRaises(ValueError):
            p.Registry(False, True)
        for secret in (b"", b"missing-colon", b"owner:"):
            with patch("sys.stdin", io.TextIOWrapper(io.BytesIO(secret))), self.assertRaises(ValueError):
                p.Registry(True, True)
        with patch("sys.stdin", io.TextIOWrapper(io.BytesIO(b"owner:placeholder\n"))):
            registry = p.Registry(True, True)
            self.assertTrue(registry.headers["Authorization"].startswith("Basic "))

    def test_catalog_fixture_requires_exact_owner_versions_and_verified_flag(self):
        repo = {"repository_id": "5f8a019b-c5aa-480b-b2e9-53756846a757",
                "url": "oci://registry-1.docker.io/mohankrishna999/kuberight", "verified_publisher": True}
        package = {"name": "kuberight", "version": VERSION, "app_version": APP, "repository": repo}
        self.assertTrue(p.catalog_matches(package, VERSION, APP))
        for key, value in (("verified_publisher", False), ("verified_publisher", "true"),
                           ("repository_id", "another-id"), ("url", "oci://example.invalid")):
            self.assertFalse(p.catalog_matches(package | {"repository": repo | {key: value}}, VERSION, APP))
        self.assertFalse(p.catalog_matches(package, APP, VERSION))


if __name__ == "__main__":
    unittest.main()

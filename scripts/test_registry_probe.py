import sys
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).parent))
import registry_probe


class Response:
    def __init__(self, code, payload, headers=None):
        self.code = code
        self.headers = headers or {}
        self.payload = payload

    def read(self):
        return self.payload


class RegistryProbeTests(unittest.TestCase):
    def test_only_manifest_unknown_is_missing(self):
        response = Response(404, b'{"errors":[{"code":"MANIFEST_UNKNOWN"}]}')
        with patch.object(registry_probe, "request", return_value=response):
            self.assertEqual(
                registry_probe.probe("docker.io/owner/repo:rc"),
                {"state": "missing", "reference": "docker.io/owner/repo:rc"},
            )

    def test_name_unknown_is_not_missing(self):
        response = Response(404, b'{"errors":[{"code":"NAME_UNKNOWN"}]}')
        with patch.object(registry_probe, "request", return_value=response):
            with self.assertRaisesRegex(RuntimeError, "not MANIFEST_UNKNOWN"):
                registry_probe.probe("docker.io/owner/repo:rc")

    def test_unparseable_404_fails_closed(self):
        response = Response(404, b"upstream proxy error")
        with patch.object(registry_probe, "request", return_value=response):
            with self.assertRaisesRegex(RuntimeError, "unparseable 404"):
                registry_probe.probe("docker.io/owner/repo:rc")

    def test_present_manifest_requires_valid_digest_and_document(self):
        body = b'{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json"}'
        response = Response(200, body, {"Docker-Content-Digest": "sha256:" + "a" * 64})
        with patch.object(registry_probe, "request", return_value=response):
            result = registry_probe.probe("docker.io/owner/repo:rc")
        self.assertEqual(result["state"], "present")
        self.assertEqual(result["digest"], "sha256:" + "a" * 64)


if __name__ == "__main__":
    unittest.main()

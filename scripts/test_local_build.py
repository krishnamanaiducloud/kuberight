"""Offline isolation and failure-path tests for the private artifact builders."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import local_build as local


class LocalBuildTest(unittest.TestCase):
    def invoke(self, mode, destination):
        return local.build_local(mode, destination, "0.1.0-rc.14", "0.1.0-rc.14.2")

    def test_rejects_in_tree_and_unknown_modes(self):
        with patch.object(local.subprocess, "run") as run:
            for mode in ("publish", "package", "build"):
                with self.assertRaises(ValueError):
                    self.invoke(mode, Path.cwd() / "forbidden")
            run.assert_not_called()

    def test_preserves_existing_artifacts(self):
        with tempfile.TemporaryDirectory() as tmp:
            f = Path(tmp) / "kuberight.oci.tar"
            f.write_bytes(b"existing")
            with self.assertRaises(ValueError):
                self.invoke("build", Path(tmp))
            self.assertEqual(f.read_bytes(), b"existing")

    def test_snapshot_rejects_unsafe_paths(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            env = root / "web/.env.local"
            env.parent.mkdir()
            env.write_text("dummy")
            for name in (b"../build", b"web/.env.local", b"web/missing"):
                with patch.object(local, "git", side_effect=[str(root).encode(), b"0" * 40, name + b"\0"]):
                    with self.assertRaises(ValueError):
                        local.snapshot(root, root / "out", root / "manifest")
            self.assertFalse((root / "manifest").exists())

    def test_no_completed_manifest_on_failed_build(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "out"
            with patch.object(local, "build_image", side_effect=ValueError("invalid OCI index")):
                with self.assertRaisesRegex(ValueError, "invalid OCI"):
                    self.invoke("build", output)
            self.assertFalse((output / "SHA256SUMS").exists())

    def test_build_is_local_multiarch_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            stage = Path(tmp)
            (stage / "buildx.json").write_text("{}")
            with patch.object(local, "snapshot", return_value="abc"), patch.object(local.subprocess, "run") as build:
                with self.assertRaisesRegex(ValueError, "OCI digest"):
                    local.build_image(Path.cwd(), stage, "0.1.0-rc.14")
            build.assert_called_once()
            command = build.call_args.args[0]
            self.assertEqual(command[:3], ["docker", "buildx", "build"])
            self.assertIn("linux/amd64,linux/arm64", command)
            self.assertIn("type=oci,dest=kuberight.oci.tar", command)
            self.assertNotIn("--push", command)

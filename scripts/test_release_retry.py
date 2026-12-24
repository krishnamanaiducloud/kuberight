"""Exercise the release workflow's image promotion and digest receipt offline."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import textwrap
import unittest


WORKFLOW = Path(__file__).resolve().parents[1] / ".github/workflows/release.yaml"
BASH = shutil.which("bash")
if os.name == "nt":
    # The WindowsApps bash shim would run in WSL with different file paths.
    git = shutil.which("git")
    if not git:
        raise RuntimeError("Git for Windows is required for the offline workflow tests")
    BASH = str(Path(git).resolve().parents[1] / "bin/bash.exe")

IMAGE = "registry.invalid/example/image"
INDEX = "sha256:" + hashlib.sha256(b"verified").hexdigest()
AMD64 = "sha256:" + "a" * 64
ARM64 = "sha256:" + "b" * 64


class ReleaseRetryTests(unittest.TestCase):
    def run_steps(self, image_state, remote="verified"):
        workflow = WORKFLOW.read_text(encoding="utf-8")
        block = workflow.split("      - name: Promote verified digests to immutable version tags\n", 1)[1]
        block = block.split("      - name: Publish verified Helm chart to Docker Hub OCI\n", 1)[0]
        # Execute the actual shell blocks with synthetic manifest bytes. No
        # registry, Docker daemon or GitHub credentials are used.
        stubs = r"""
            skopeo() {
              case "$1" in
                copy)
                  test "$*" = "copy --all --preserve-digests docker://$BACKEND_IMAGE@$KUBERIGHT_DIGEST docker://$BACKEND_IMAGE:$VERSION"
                  echo copy >> calls
                  ;;
                inspect)
                  test "$*" = "inspect --raw docker://$BACKEND_IMAGE:$VERSION"
                  echo inspect >> calls
                  printf '%s' "$REMOTE"
                  ;;
                *) exit 99 ;;
              esac
            }
            docker() {
              test "$*" = "buildx imagetools inspect $BACKEND_IMAGE:$VERSION"
              echo docker >> calls
            }
        """
        env = {
            "PATH": "/usr/bin:/bin", "BACKEND_IMAGE": IMAGE, "VERSION": "1.2.3",
            "KUBERIGHT_DIGEST": INDEX, "KUBERIGHT_AMD64_DIGEST": AMD64,
            "KUBERIGHT_ARM64_DIGEST": ARM64, "REMOTE": remote,
        }
        if os.name == "nt":
            env["SystemRoot"] = os.environ["SystemRoot"]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "calls").touch()
            result = None
            for step in block.split("      - name: "):
                header, commands = step.split("        run: |\n", 1)
                if "        if:" in header:
                    self.assertIn("        if: steps.tag-preflight.outputs.image_state == 'missing'\n", header)
                    if image_state != "missing":
                        continue
                result = subprocess.run(
                    [BASH, "--noprofile", "--norc", "-c", textwrap.dedent(stubs) + textwrap.dedent(commands)],
                    cwd=root, env=env, capture_output=True, text=True, timeout=10, check=False,
                )
                if result.returncode:
                    break
            self.assertIsNotNone(result, "The published tag must be verified even on a fresh retry runner")
            self.assertEqual(result.returncode, 0 if remote == "verified" else 1, result.stderr)
            receipt = root / "release-digests.txt"
            return ((root / "calls").read_text().splitlines(), receipt.read_text() if receipt.exists() else None)

    def test_promotion_and_retry_write_identical_receipts(self):
        expected = f"index={IMAGE}@{INDEX}\nlinux/amd64={AMD64}\nlinux/arm64={ARM64}\n"
        for state in ("missing", "present"):
            with self.subTest(state=state):
                calls, receipt = self.run_steps(state)
                self.assertEqual(receipt, expected)
                self.assertEqual(calls, (["copy"] if state == "missing" else []) + ["inspect", "docker"])

    def test_tag_changed_after_preflight_cannot_issue_a_receipt(self):
        calls, receipt = self.run_steps("present", remote="conflicting")
        self.assertEqual(calls, ["inspect"])
        self.assertIsNone(receipt)


if __name__ == "__main__":
    unittest.main()

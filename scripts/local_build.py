"""Private OCI and chart builders. Neither command modifies Git or a registry."""

import hashlib
import json
import re
import shutil
import subprocess
import tarfile
import tempfile
from datetime import datetime, timezone
from pathlib import Path


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True, timeout=60).stdout


def snapshot(root, context, manifest):
    if Path(git("rev-parse", "--show-toplevel").decode().strip()).resolve() != root:
        raise ValueError("Run at the Git worktree root")
    head = git("rev-parse", "HEAD").decode().strip()
    if not re.fullmatch(r"[0-9a-f]{40,64}", head):
        raise ValueError("Invalid Git revision")
    names = git("ls-files", "-co", "-z", "--exclude-standard", "--", "cmd", "internal", "web")
    paths = sorted(set(names.decode().rstrip("\0").split("\0")))
    paths.extend(["Dockerfile", ".dockerignore", "go.sum", "go.mod", "LICENSE"])
    hashes = []
    for name in paths:
        src = root / name
        if (not name or not src.is_file() or src.resolve() != src or not src.is_relative_to(root)
                or ".." in Path(name).parts or any(c in name for c in "\n\r\\")
                or src.name.startswith(".env") or src.suffix.lower() in {".key", ".pem", ".pfx"}):
            raise ValueError(f"Unsafe or missing build input: {name!r}")
        target = context / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, target)
        if name != "LICENSE":
            hashes.append(f"{sha256(target)}  {name}\n")
    manifest.write_text("".join(hashes), encoding="utf-8", newline="\n")
    return f"{head}-local.{sha256(manifest)[:16]}"


def build_image(root, stage, app):
    with tempfile.TemporaryDirectory(dir=stage) as tmp:
        context = Path(tmp)
        revision = snapshot(root, context, stage / "source-files.sha256")
        stamp = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        subprocess.run([
            "docker", "buildx", "build", "--platform", "linux/amd64,linux/arm64",
            "--target", "production", "--provenance=mode=min", "--progress=plain",
            "--build-arg", f"VERSION={app}", "--build-arg", f"VCS_REF={revision}",
            "--build-arg", f"BUILD_DATE={stamp}", "--metadata-file", "buildx.json",
            "--tag", f"127.0.0.1:15125/recovery/kuberight:{app}",
            "--output", "type=oci,dest=kuberight.oci.tar", str(context),
        ], check=True, cwd=stage, timeout=3600)
    meta = json.loads((stage / "buildx.json").read_bytes())
    digest = meta.get("containerimage.digest", "")
    if not re.fullmatch("sha256:[0-9a-f]{64}", digest):
        raise ValueError("Missing OCI digest")
    with tarfile.open(stage / "kuberight.oci.tar") as tar:
        roots = json.load(tar.extractfile("index.json"))["manifests"]
        if len(roots) != 1 or roots[0]["digest"] != digest:
            raise ValueError("Unexpected exported OCI index")
        data = tar.extractfile("blobs/sha256/" + digest.split(":")[1]).read()
        if "sha256:" + hashlib.sha256(data).hexdigest() != digest:
            raise ValueError("OCI index checksum mismatch")
        platforms = {(m["platform"]["os"], m["platform"]["architecture"])
                     for m in json.loads(data)["manifests"] if "platform" in m}
        if not {("linux", "amd64"), ("linux", "arm64")} <= platforms:
            raise ValueError("Missing Linux platform")
    return {"revision": revision, "index": digest}


def package_chart(root, stage, app, version):
    chart = root / "charts/kuberight"
    if any(p.is_symlink() for p in chart.rglob("*")):
        raise ValueError("Symlinks are not allowed in chart inputs")
    subprocess.run(["helm", "lint", "--strict", str(chart)], check=True, timeout=120)
    subprocess.run(["helm", "package", str(chart), "--destination", str(stage)], check=True, timeout=120)
    package = stage / f"kuberight-{version}.tgz"
    with tarfile.open(package, "r:gz") as tar:
        manifest = tar.extractfile("kuberight/Chart.yaml").read().decode()
        for field, expected in [("version", version), ("appVersion", app)]:
            if not re.search(rf'^{field}:\s*"?{re.escape(expected)}"?\s*$', manifest, re.M):
                raise ValueError(f"Unexpected packaged {field}")
        if not tar.getmember("kuberight/README.md").isfile():
            raise ValueError("Chart README is missing")
    return {"package": package.name, "chart_sha256": sha256(package)}


def build_local(mode, directory, app, chart_version):
    root = Path.cwd().resolve()
    directory = Path(directory).expanduser().resolve()
    if mode not in ("build", "package") or directory.is_relative_to(root):
        raise ValueError("Select a local build mode and a new directory outside the worktree")
    if directory.exists():
        raise ValueError("Output already exists. Use a fresh directory to preserve prior artifacts.")
    directory.mkdir(mode=0o700, parents=True)
    try:
        result = (build_image(root, directory, app) if mode == "build"
                  else package_chart(root, directory, app, chart_version))
        report = {"app": app, "chart": chart_version, "mode": mode, "signed": False, **result}
        (directory / "artifacts.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
        lines = [f"{sha256(f)}  {f.name}\n" for f in sorted(directory.iterdir()) if f.is_file()]
        (directory / "SHA256SUMS").write_text("".join(lines), encoding="utf-8", newline="\n")
    except (subprocess.TimeoutExpired, tarfile.TarError, KeyError, TypeError, AttributeError) as exc:
        raise ValueError("Local artifact generation failed. Discard incomplete output.") from exc
    print(f"Unsigned local {mode} complete in {directory}. Run independent release checks before use.")

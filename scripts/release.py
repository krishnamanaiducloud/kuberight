#!/usr/bin/env python3
"""Guarded, idempotent entry points for KubeRight's trusted tag release."""
import argparse
import json
import re
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
import registry_probe


IMAGE = "docker.io/mohankrishna999/kuberight"
IDENTITY = "https://github.com/krishnamanaiducloud/kuberight/.github/workflows/release.yaml@refs/tags/"
ISSUER = "https://token.actions.githubusercontent.com"


def run(*args, capture=False, cwd=None):
    result = subprocess.run(args, check=True, text=True, capture_output=capture, cwd=cwd)
    return result.stdout.strip() if capture else ""


def version_data():
    chart = Path("charts/kuberight/Chart.yaml").read_text(encoding="utf-8")
    def field(name):
        match = re.search(rf"^{re.escape(name)}:\s*\"?([^\"\s]+)", chart, re.M)
        if not match:
            raise ValueError(f"missing {name} in Chart.yaml")
        return match.group(1)
    app, chart_version = field("appVersion"), field("version")
    package = json.loads(Path("web/package.json").read_text(encoding="utf-8"))
    lock = json.loads(Path("web/package-lock.json").read_text(encoding="utf-8"))
    if not re.fullmatch(r"0\.1\.0-rc\.[1-9][0-9]*", app):
        raise ValueError(f"unsupported release version: {app}")
    if chart_version != f"{app}.1":
        raise ValueError(f"chart version must be {app}.1, got {chart_version}")
    if any(value != app for value in (package["version"], lock["version"], lock["packages"][""]["version"])):
        raise ValueError("dashboard package and lockfile versions must match chart appVersion")
    meta = Path("docs/metadata/artifacthub-repo.yml").read_text(encoding="utf-8")
    repository_id = re.search(r'^repositoryID:\s*"?([^"\s]+)', meta, re.M)
    if not repository_id or repository_id.group(1) != "5f8a019b-c5aa-480b-b2e9-53756846a757":
        raise ValueError("Artifact Hub metadata repository ID mismatch")
    return app, chart_version


def publish(app, chart_version):
    tag = f"v{app}"
    if run("git", "branch", "--show-current", capture=True) != "main":
        raise ValueError("publish requires a reviewed checkout on local main")
    if run("git", "status", "--porcelain", capture=True):
        raise ValueError("publish requires a clean worktree")
    run("git", "fetch", "origin", "main", "--quiet")
    if run("git", "rev-parse", "HEAD", capture=True) != run("git", "rev-parse", "origin/main", capture=True):
        raise ValueError("publish requires HEAD to equal origin/main")
    run("gh", "auth", "status")
    repository = run("gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner", capture=True)
    secret_names = set(filter(None, run("gh", "secret", "list", "--env", "dockerhub-release", "--json", "name", "--jq", ".[].name", capture=True).splitlines()))
    required = {"DOCKERHUB_USERNAME", "DOCKERHUB_TOKEN"}
    if not required.issubset(secret_names):
        raise ValueError("protected dockerhub-release environment is missing required secret names")
    if run("git", "ls-remote", "--tags", "origin", f"refs/tags/{tag}", f"refs/tags/{tag}^{{}}", capture=True):
        raise ValueError(f"immutable source tag already exists: {tag}")
    for candidate in (f"{IMAGE}:{app}", f"{IMAGE}:{chart_version}"):
        state = registry_probe.probe(candidate)["state"]
        if state != "missing":
            raise ValueError(f"immutable registry tag already exists: {candidate}")
    print(f"Publishing {repository} {tag} by creating the protected workflow trigger.")
    run("git", "tag", "-a", tag, "-m", f"KubeRight {app}")
    run("git", "push", "origin", tag)


def resume(app):
    tag = f"v{app}"
    runs = json.loads(run("gh", "run", "list", "--workflow", "release.yaml", "--limit", "30", "--json", "databaseId,headBranch,status,conclusion", capture=True))
    candidate = next((item for item in runs if item["headBranch"] == tag), None)
    if not candidate:
        raise ValueError(f"no release workflow run found for {tag}")
    if candidate["status"] != "completed" or candidate["conclusion"] not in {"failure", "cancelled", "timed_out"}:
        raise ValueError(f"release workflow {candidate['databaseId']} is not a completed retryable failure")
    run("gh", "run", "rerun", str(candidate["databaseId"]), "--failed")


def verify(app, chart_version):
    tag = f"v{app}"
    release = json.loads(run("gh", "release", "view", tag, "--json", "tagName,isPrerelease,assets", capture=True))
    if release["tagName"] != tag or not release["isPrerelease"]:
        raise ValueError("release tag or prerelease status is incorrect")
    names = {asset["name"] for asset in release["assets"]}
    chart_name = f"kuberight-{chart_version}.tgz"
    expected = {chart_name, f"{chart_name}.sha256", f"{chart_name}.sigstore.json", "release-digests.txt",
                "kuberight-linux-amd64.spdx.json", "kuberight-linux-arm64.spdx.json",
                "kuberight-trivy-linux-amd64.json", "kuberight-trivy-linux-arm64.json", "grype-amd64.json", "grype-arm64.json",
                f"kuberight-release-bundle-{app}.tar.gz", f"kuberight-release-bundle-{app}.tar.gz.sigstore.json"}
    if not expected.issubset(names):
        raise ValueError(f"release is missing assets: {sorted(expected - names)}")
    with tempfile.TemporaryDirectory(prefix="kuberight-release-verify-") as temp:
        run("gh", "release", "download", tag, "--dir", temp)
        chart = Path(temp, chart_name)
        run("sha256sum", "--check", f"{chart_name}.sha256", cwd=temp)
        run("cosign", "verify-blob", str(chart), "--bundle", f"{chart}.sigstore.json",
            "--certificate-identity", IDENTITY + tag, "--certificate-oidc-issuer", ISSUER)
        bundle_name = f"kuberight-release-bundle-{app}.tar.gz"
        bundle = Path(temp, bundle_name)
        run("cosign", "verify-blob", str(bundle), "--bundle", f"{bundle}.sigstore.json",
            "--certificate-identity", IDENTITY + tag, "--certificate-oidc-issuer", ISSUER)
        archive_dir = Path(temp, "release-bundle")
        archive_dir.mkdir()
        with tarfile.open(bundle, "r:gz") as archive:
            members = archive.getmembers()
            for member in members:
                path = Path(member.name)
                if path.is_absolute() or ".." in path.parts or member.issym() or member.islnk():
                    raise ValueError("release bundle contains an unsafe archive path")
            archive.extractall(archive_dir, members=members)
        run("sha256sum", "--check", "SHA256SUMS", cwd=archive_dir)
        manifest = json.loads(Path(archive_dir, "release-manifest.json").read_text(encoding="utf-8"))
        if manifest.get("version") != app or manifest.get("chartVersion") != chart_version:
            raise ValueError("release bundle manifest versions do not match the release")
        if manifest.get("image") != IMAGE or not re.fullmatch(r"sha256:[0-9a-f]{64}", manifest.get("indexDigest", "")):
            raise ValueError("release bundle manifest image reference or digest is invalid")
        import hashlib
        raw_manifest = subprocess.run(
            ("skopeo", "inspect", "--raw", f"oci-archive:{archive_dir}/image/kuberight.oci.tar"),
            check=True, capture_output=True,
        ).stdout
        if "sha256:" + hashlib.sha256(raw_manifest).hexdigest() != manifest["indexDigest"]:
            raise ValueError("release bundle OCI archive does not match its manifest index digest")
        digest_file = Path(archive_dir, "image/release-digests.txt").read_text(encoding="utf-8").splitlines()
        digests = dict(line.split("=", 1) for line in digest_file if "=" in line)
        index_ref = digests.get("index", "")
        if index_ref.count("@") != 1 or not index_ref.startswith(IMAGE + "@sha256:"):
            raise ValueError("release-digests.txt has an invalid image reference")
        digest = index_ref.split("@", 1)[1]
        if digest != manifest["indexDigest"]:
            raise ValueError("release-digests.txt and release manifest disagree")
        registry = registry_probe.probe(f"{IMAGE}:{app}")
        if registry.get("digest") != digest:
            raise ValueError("published image tag does not match the release digest")
        run("cosign", "verify", "--certificate-identity", IDENTITY + tag,
            "--certificate-oidc-issuer", ISSUER, IMAGE + "@" + digest)
        run("cosign", "verify-attestation", "--type", "spdxjson", "--certificate-identity", IDENTITY + tag,
            "--certificate-oidc-issuer", ISSUER, IMAGE + "@" + digest)
        bundled_chart = archive_dir / "chart" / chart_name
        chart_metadata = run("helm", "show", "chart", str(bundled_chart), capture=True)
        if f"version: {chart_version}" not in chart_metadata or f"appVersion: {app}" not in chart_metadata:
            raise ValueError("downloaded Helm chart metadata does not match the release versions")
        for arch in ("amd64", "arm64"):
            trivy = json.loads(Path(temp, f"kuberight-trivy-linux-{arch}.json").read_text(encoding="utf-8"))
            if not trivy.get("Results") or not any(result.get("Packages") for result in trivy["Results"]):
                raise ValueError(f"Trivy report has no inventory for {arch}")
            if any(result.get("Vulnerabilities") for result in trivy["Results"]):
                raise ValueError(f"Trivy reported vulnerabilities for {arch}")
            grype = json.loads(Path(temp, f"grype-{arch}.json").read_text(encoding="utf-8"))
            if not grype.get("source", {}).get("type") or grype.get("matches") != []:
                raise ValueError(f"Grype report is missing or contains findings for {arch}")
            sbom = json.loads(Path(temp, f"kuberight-linux-{arch}.spdx.json").read_text(encoding="utf-8"))
            if not sbom.get("packages"):
                raise ValueError(f"SBOM has no package inventory for {arch}")
    print(f"Verified release assets, checksums, keyless identity and OCI digest for {tag}.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_mutually_exclusive_group(required=True)
    for mode in ("dry-run", "resume", "verify-only", "publish"):
        group.add_argument(f"--{mode}", action="store_true")
    args = parser.parse_args()
    app, chart_version = version_data()
    print(f"Candidate: app={app} chart={chart_version} image={IMAGE}:{app}")
    if args.dry_run:
        print("Local release metadata is consistent. Dry run made no external changes.")
    elif args.publish:
        publish(app, chart_version)
    elif args.resume:
        resume(app)
    else:
        verify(app, chart_version)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, subprocess.CalledProcessError, OSError, json.JSONDecodeError) as exc:
        print(f"release command failed closed: {exc}", file=sys.stderr)
        raise SystemExit(1)

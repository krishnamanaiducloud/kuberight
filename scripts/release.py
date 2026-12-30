#!/usr/bin/env python3
"""Guarded, idempotent entry points for KubeRight's trusted tag release."""
import argparse
import hashlib
import json
import re
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
import registry_probe


IMAGE = "docker.io/mohankrishna999/kuberight-runtime"
IDENTITY = "https://github.com/krishnamanaiducloud/kuberight/.github/workflows/release.yaml@refs/tags/"
ISSUER = "https://token.actions.githubusercontent.com"


def run(*args, capture=False, cwd=None):
    result = subprocess.run(args, check=True, text=True, capture_output=capture, cwd=cwd)
    return result.stdout.strip() if capture else ""


def chart_versions(chart):
    def field(name):
        lines = re.findall(rf"^{re.escape(name)}:([^\n]*)$", chart, re.M)
        if len(lines) != 1 or not (match := re.fullmatch(r"""(["']?)([\w.-]+)\1""", lines[0].strip())):
            raise ValueError(f"missing, duplicate or malformed {name} in Chart.yaml")
        return match.group(2)
    if field("name") != "kuberight" or field("apiVersion") != "v2":
        raise ValueError("unexpected chart identity")
    app, chart_version = field("appVersion"), field("version")
    if not re.fullmatch(r"0\.1\.0-rc\.[1-9][0-9]*", app):
        raise ValueError(f"unsupported release version: {app}")
    if not re.fullmatch(re.escape(app) + r"\.[1-9][0-9]*", chart_version):
        raise ValueError(f"chart version must be {app}.<positive revision>, got {chart_version}")
    return app, chart_version


def version_data():
    app, chart_version = chart_versions(Path("charts/kuberight/Chart.yaml").read_text(encoding="utf-8"))
    package = json.loads(Path("web/package.json").read_text(encoding="utf-8"))
    lock = json.loads(Path("web/package-lock.json").read_text(encoding="utf-8"))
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
    for candidate in (f"{IMAGE}:{app}", f"docker.io/mohankrishna999/kuberight:{chart_version}"):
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


def sha256(stream):
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
    return digest.hexdigest()


def safe_name(name):
    if any(part in ("", ".", "..") or not re.fullmatch(r"[\w.@+-]+", part)
           or part.endswith(".") for part in name.split("/")):
        raise ValueError(f"unsafe path: {name!r}")


def check_files(root):
    if root.is_symlink() or not root.is_dir():
        raise ValueError("expected a local bundle directory")
    actual = set()
    for path in root.rglob("*"):
        if path.is_symlink() or getattr(path, "is_junction", lambda: False)():
            raise ValueError("links are forbidden in the bundle")
        if not path.is_dir():
            if not path.is_file():
                raise ValueError("non-regular bundle member")
            actual.add(path.relative_to(root).as_posix())
    expected = {}
    for line in (root / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  (.+)", line)
        if not match:
            raise ValueError("malformed SHA256SUMS")
        digest, name = match.groups()
        safe_name(name)
        if name in expected:
            raise ValueError("duplicate checksum path")
        expected[name] = digest
    if not expected or set(expected) != actual - {"SHA256SUMS"}:
        raise ValueError("SHA256SUMS must cover exactly the bundle contents")
    for name, digest in expected.items():
        with (root / name).open("rb") as stream:
            if sha256(stream) != digest:
                raise ValueError(f"checksum mismatch: {name}")
    return expected


def archive_files(archive, prefix=""):
    names = set()
    for member in archive:
        safe_name(member.name)
        if (member.name in names or not (member.isfile() or member.isdir())
                or not member.name.startswith(prefix)):
            raise ValueError(f"unsafe or duplicate archive member: {member.name}")
        names.add(member.name)
    return {name for name in names if archive.getmember(name).isfile()}


def check_image(archive, app, hashes):
    index_type = "application/vnd.oci.image.index.v1+json"
    manifest_type = "application/vnd.oci.image.manifest.v1+json"
    files = archive_files(archive)
    blobs = {}
    for name in files - {"oci-layout", "index.json"}:
        if not re.fullmatch(r"blobs/sha256/[0-9a-f]{64}", name):
            raise ValueError("unexpected OCI archive member")
        with archive.extractfile(name) as stream:
            digest = sha256(stream)
        if digest != name.split("/")[-1]:
            raise ValueError("OCI blob checksum mismatch")
        blobs[f"sha256:{digest}"] = archive.getmember(name)
    used = set()

    def blob(desc, read=True):
        member = blobs[desc["digest"]]
        if type(desc["size"]) is not int or desc["size"] != member.size or not member.size:
            raise ValueError("invalid OCI descriptor size")
        used.add(desc["digest"])
        if read:
            if member.size > 8 * 1024 * 1024:
                raise ValueError("oversized OCI metadata")
            return json.load(archive.extractfile(member))

    layout = json.load(archive.extractfile("oci-layout"))
    top = json.load(archive.extractfile("index.json"))
    ref, = top["manifests"]
    if (layout["imageLayoutVersion"] != "1.0.0" or top["schemaVersion"] != 2
            or top["mediaType"] != index_type or ref["mediaType"] != index_type
            or ref["annotations"]["org.opencontainers.image.ref.name"] != app
            or ref["digest"] != "sha256:" + hashes["image_index"]):
        raise ValueError("OCI index does not match validation metadata")
    index = blob(ref)
    configs = {}
    if index["schemaVersion"] != 2 or index["mediaType"] != index_type:
        raise ValueError("incorrect OCI schema")
    for desc in index["manifests"]:
        manifest = blob(desc)
        if (manifest["schemaVersion"] != 2 or not manifest["layers"]
                or desc["mediaType"] != manifest_type or manifest["mediaType"] != manifest_type):
            raise ValueError("invalid OCI manifest")
        config = blob(manifest["config"])
        for layer in manifest["layers"]:
            blob(layer, read=False)
        arch = desc["platform"]["architecture"]
        os_name = desc["platform"]["os"]
        if (arch, os_name) == ("unknown", "unknown"):
            annotations = desc["annotations"]
            if (annotations["vnd.docker.reference.type"] != "attestation-manifest"
                    or annotations["vnd.docker.reference.digest"] not in
                    {"sha256:" + hashes[a] for a in ("amd64", "arm64")}):
                raise ValueError("invalid OCI attestation reference")
            continue
        if (arch not in ("amd64", "arm64") or arch in configs or os_name != "linux"
                or manifest["config"]["mediaType"] != "application/vnd.oci.image.config.v1+json"
                or any(layer["mediaType"] not in {"application/vnd.oci.image.layer.v1.tar",
                                                  "application/vnd.oci.image.layer.v1.tar+gzip",
                                                  "application/vnd.oci.image.layer.v1.tar+zstd"}
                       for layer in manifest["layers"])
                or config["architecture"] != arch or config["os"] != os_name
                or desc["digest"] != "sha256:" + hashes[arch]):
            raise ValueError("OCI platform mismatch")
        configs[arch] = manifest["config"]["digest"]
    if set(configs) != {"amd64", "arm64"} or used != set(blobs):
        raise ValueError("incomplete OCI platforms or unreferenced blobs")
    return configs


def check_inventory(root, arch, manifest, config):
    def report(kind):
        return json.loads((root / "security" / f"{arch}.{kind}.json").read_bytes())

    trivy, grype, syft, spdx = map(report, ("trivy", "grype", "syft", "spdx"))
    for target in (syft["source"]["metadata"], grype["source"]["target"]):
        if target["manifestDigest"] != "sha256:" + manifest or target["imageID"] != config:
            raise ValueError(f"inventory mismatch for {arch}")
    for packages in (syft["artifacts"], spdx["packages"]):
        if not isinstance(packages, list) or not packages or not all(p["name"] for p in packages):
            raise ValueError(f"missing package inventory for {arch}")
    if not any(p.get("versionInfo") == "sha256:" + manifest for p in spdx["packages"]):
        raise ValueError(f"SPDX inventory mismatch for {arch}")
    results = trivy["Results"]
    if (trivy["Metadata"]["ImageID"] != config or not isinstance(results, list)
            or not any(isinstance(r.get("Packages"), list) and r["Packages"] for r in results)
            or any(r.get("Vulnerabilities", []) != [] for r in results)
            or grype["matches"] != []):
        raise ValueError(f"unexpected image, missing inventory or scan findings for {arch}")


def verify_local(root, app, chart_version):
    sums = check_files(root)
    data = json.loads((root / "validation.json").read_bytes())
    hashes = data["sha256"]
    chart = f"charts/kuberight-{chart_version}.tgz"
    if (data["app"] != app or data["chart"] != chart_version or hashes["helm_tgz"] != sums[chart]
            or chart_versions((root / "charts/kuberight/Chart.yaml").read_text(encoding="utf-8"))
            != (app, chart_version)):
        raise ValueError("bundle version or Helm checksum mismatch")
    with tarfile.open(root / chart, "r:gz") as archive:
        names = archive_files(archive, "kuberight/")
        if not {"kuberight/values.yaml", "kuberight/templates/deployment.yaml"} <= names:
            raise ValueError("incomplete chart package")
        if chart_versions(archive.extractfile("kuberight/Chart.yaml").read().decode()) != (app, chart_version):
            raise ValueError("packaged chart version mismatch")
    with tarfile.open(root / "image/kuberight.oci.tar", "r:") as archive:
        configs = check_image(archive, app, hashes)
    for arch, config in configs.items():
        check_inventory(root, arch, hashes[arch], config)
    print(f"Verified {len(sums)} local files, chart, OCI index sha256:{hashes['image_index']} "
          "and amd64/arm64 inventories. Offline integrity only, no signature or production approval.")


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--app-version")
    parser.add_argument("--chart-version")
    group = parser.add_mutually_exclusive_group(required=True)
    for mode in ("build-local", "package-local", "verify-local"):
        group.add_argument(f"--{mode}", metavar="DIRECTORY", type=Path)
    for mode in ("dry-run", "resume", "verify-only", "publish"):
        group.add_argument(f"--{mode}", action="store_true")
    args = parser.parse_args()
    app, chart_version = version_data()
    if args.app_version not in (None, app) or args.chart_version not in (None, chart_version):
        raise ValueError("requested versions disagree with repository metadata")
    print(f"Candidate: app={app} chart={chart_version} image={IMAGE}:{app}")
    if args.dry_run:
        print("Local release metadata is consistent. Dry run made no external changes.")
    elif args.verify_local:
        verify_local(args.verify_local, app, chart_version)
    elif args.build_local or args.package_local:
        from local_build import build_local
        build_local("build" if args.build_local else "package",
                    args.build_local or args.package_local, app, chart_version)
    elif args.publish:
        publish(app, chart_version)
    elif args.resume:
        resume(app)
    elif args.verify_only:
        verify(app, chart_version)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, subprocess.CalledProcessError, OSError, tarfile.TarError,
            KeyError, TypeError, AttributeError, EOFError) as exc:
        print(f"release command failed closed: {exc}", file=sys.stderr)
        raise SystemExit(1)

#!/usr/bin/env python3
"""Promote a verified KubeRight OCI archive and Helm package inside the loopback registry."""
import argparse
import base64
import hashlib
import http.client
import json
import re
import ssl
import sys
import tarfile
import time
from pathlib import Path
from urllib.parse import urlsplit

HOST = "127.0.0.1:15125"
REPO = "lab-promotion/kuberight"
TARGET = HOST + "/" + REPO
DEST = "/v2/" + REPO + "/"
SOURCE = "/v2/helm/kuberight/"
INDEX = "application/vnd.oci.image.index.v1+json"
MANIFEST = "application/vnd.oci.image.manifest.v1+json"
CHART = "application/vnd.cncf.helm.chart.content.v1.tar+gzip"
CONFIG = "application/vnd.cncf.helm.config.v1+json"
MAX_BYTES = 64 << 20


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def verify(data, descriptor):
    require(len(data) == descriptor["size"] and digest(data) == descriptor["digest"], "descriptor checksum or size mismatch")
    return data


def catalog_matches(package, chart_version, app_version):
    """Offline Artifact Hub API fixture check. Never contacts or changes the catalog."""
    repo = package.get("repository")
    return (isinstance(repo, dict) and package.get("name") == "kuberight"
            and package.get("version") == chart_version and package.get("app_version") == app_version
            and repo.get("repository_id") == "5f8a019b-c5aa-480b-b2e9-53756846a757"
            and repo.get("url") == "oci://registry-1.docker.io/mohankrishna999/kuberight"
            and repo.get("verified_publisher") is True)


def read_member(archive, name):
    item = archive.getmember(name)
    require(item.isfile() and item.size <= MAX_BYTES, "invalid archive member")
    with archive.extractfile(item) as stream:
        return stream.read()


def inputs(image, chart, image_digest, chart_digest):
    require(re.fullmatch(r"sha256:[0-9a-f]{64}", chart_digest), "invalid chart digest")
    require(chart.stat().st_size <= MAX_BYTES, "chart too large")
    chart_bytes = chart.read_bytes()
    with tarfile.open(chart, "r:gz") as archive:
        metadata = read_member(archive, "kuberight/Chart.yaml").decode()
    fields = dict(re.findall(r'^(name|appVersion|version):\s*"?([a-zA-Z0-9.-]+)"?\s*$', metadata, re.M))
    app, version = fields["appVersion"], fields["version"]
    require(fields["name"] == "kuberight" and re.fullmatch(r"\d+\.\d+\.\d+-rc\.\d+", app)
            and re.fullmatch(re.escape(app) + r"\.[1-9]\d*", version), "expected distinct KubeRight RC versions")
    blobs, manifests = {}, {}
    with tarfile.open(image, "r:") as archive:
        def read(desc):
            key = desc["digest"]
            require(re.fullmatch(r"sha256:[0-9a-f]{64}", key), "invalid OCI digest")
            return verify(read_member(archive, "blobs/sha256/" + key[7:]), desc)

        root, = json.loads(read_member(archive, "index.json"))["manifests"]
        require(root["mediaType"] == INDEX and root["digest"] == image_digest
                and root["annotations"]["org.opencontainers.image.ref.name"] == app, "image version or digest mismatch")
        index = read(root)
        platforms = set()
        for child in json.loads(index)["manifests"]:
            platform = child["platform"]
            platforms.add((platform["os"], platform["architecture"]))
            require(child["mediaType"] == MANIFEST, "unsupported child media type")
            raw = manifests[child["digest"]] = read(child)
            child_doc = json.loads(raw)
            for desc in [child_doc["config"], *child_doc["layers"]]:
                if desc["digest"] not in blobs:
                    blobs[desc["digest"]] = read(desc)
                verify(blobs[desc["digest"]], desc)
        require({("linux", "amd64"), ("linux", "arm64")} <= platforms, "image lacks required platforms")
    return app, version, index, manifests, blobs, chart_bytes, chart_digest


class Retry(Exception):
    """A read or write may have been interrupted. Start with a fresh preflight."""


class Registry:
    def __init__(self, tls=False, auth=False):
        self.connection = http.client.HTTPSConnection if tls else http.client.HTTPConnection
        self.headers = {"Accept": INDEX + ", " + MANIFEST + ", application/octet-stream"}
        if auth:
            require(tls and not sys.stdin.isatty(), "private auth requires TLS and a protected stdin pipe")
            secret = sys.stdin.buffer.readline(8193).rstrip(b"\r\n")
            require(0 < len(secret) <= 8192 and all(secret.partition(b":")[::2]) and b":" in secret, "expected username:token on stdin")
            self.headers["Authorization"] = "Basic " + base64.b64encode(secret).decode()

    def request(self, method, path, data=None, headers=None):
        require(path.startswith(DEST) or (method == "GET" and path.startswith(SOURCE)), "outside approved repository")
        conn = self.connection(HOST, timeout=25)
        try:
            conn.request(method, path, data, self.headers | (headers or {}))
            response = conn.getresponse()
            body = response.read(MAX_BYTES + 1)
            require(len(body) <= MAX_BYTES, "oversized registry response")
            if response.status in (408, 429, 500, 502, 503, 504):
                raise Retry()
            if method == "GET" and response.status == 404:
                codes = {entry["code"] for entry in json.loads(body)["errors"]}
                expected = "BLOB_UNKNOWN" if "/blobs/" in path else "MANIFEST_UNKNOWN"
                require(codes and codes <= {expected, "NAME_UNKNOWN"}, "unexpected registry 404")
                return None
            expected = {"GET": 200, "POST": 202, "PUT": 201}[method]
            require(response.status == expected, f"registry {method} returned HTTP {response.status}")
            if method == "POST":
                return response.getheader("Location", "")
            if method == "GET":
                require(response.getheader("Docker-Content-Digest") == digest(body), "registry digest mismatch")
                if path.startswith(SOURCE + "manifests/"):
                    require(response.headers.get_content_type() == MANIFEST, "unexpected Helm manifest content type")
            return body
        finally:
            conn.close()


def upload_path(location, key):
    target = urlsplit(location)
    prefix = DEST + "blobs/uploads/"
    require(target.netloc in ("", HOST) and target.scheme in ("", "http", "https")
            and target.path.startswith(prefix) and re.fullmatch(r"[A-Za-z0-9_-]+", target.path[len(prefix):])
            and not target.fragment and re.fullmatch(r"(?:_state=[a-zA-Z0-9_-]+(?:(?:=|%3[Dd]){1,2})?)?", target.query),
            "untrusted upload location")
    return target.path + "?" + (target.query + "&" if target.query else "") + "digest=" + key


def promote(registry, release, stop_after_image=False):
    app, version, index, children, blobs, tgz, chart_digest = release
    request = registry.request
    # Keep the original Helm metadata, manifest bytes and any provenance layer.
    chart = request("GET", SOURCE + "manifests/" + chart_digest)
    require(chart is not None and digest(chart) == chart_digest, "pinned Helm manifest unavailable")
    doc = json.loads(chart)
    require(doc["schemaVersion"] == 2 and doc["config"]["mediaType"] == CONFIG
            and doc.get("mediaType", MANIFEST) == MANIFEST, "invalid Helm manifest")
    package, = [desc for desc in doc["layers"] if desc["mediaType"] == CHART]
    chart_blobs = {package["digest"]: verify(tgz, package)}
    for desc in [doc["config"], *doc["layers"]]:
        if desc != package:
            require(re.fullmatch(r"sha256:[0-9a-f]{64}", desc["digest"]), "invalid chart descriptor")
            data = request("GET", SOURCE + "blobs/" + desc["digest"])
            require(data is not None, "missing source chart blob")
            chart_blobs[desc["digest"]] = verify(data, desc)
    config = json.loads(chart_blobs[doc["config"]["digest"]])
    require((config["name"], config["appVersion"], config["version"]) == ("kuberight", app, version), "Helm metadata mismatch")

    def check(ref, raw):
        found = request("GET", DEST + "manifests/" + ref)
        require(found is None or found == raw, f"refusing to overwrite {ref}")
        return found is not None

    def manifest(ref, raw, media):
        if check(ref, raw):
            return "identical"
        request("PUT", DEST + "manifests/" + ref, raw, {"Content-Type": media, "If-None-Match": "*"})
        require(check(ref, raw), "manifest missing after upload")
        return "created"

    def transfer(entries):
        for key, data in entries.items():
            path = DEST + "blobs/" + key
            found = request("GET", path)
            if found is None:
                location = request("POST", DEST + "blobs/uploads/", b"")
                request("PUT", upload_path(location, key), data, {"Content-Type": "application/octet-stream"})
                found = request("GET", path)
            require(found == data, "registry blob readback mismatch")

    check(app, index)
    check(version, chart)
    transfer(blobs)
    for key, raw in children.items():
        manifest(key, raw, MANIFEST)
    state = {"destination": TARGET, "image": digest(index), "children": sorted(children),
             "chart": chart_digest, "package": digest(tgz), "image_state": manifest(app, index, INDEX)}
    if stop_after_image:
        return state | {"chart_state": "interrupted"}
    transfer(chart_blobs)
    state["chart_state"] = manifest(version, chart, MANIFEST)
    require(check(app, index) and check(version, chart), "incomplete tag pair")
    return state


def run(registry, release, stop=False):
    for attempt in range(3):
        try:
            return promote(registry, release, stop)
        except ssl.SSLError:
            raise ValueError("TLS verification or handshake failed") from None
        except (Retry, OSError, http.client.HTTPException):
            if attempt == 2:
                raise ValueError("registry unavailable after three attempts") from None
            time.sleep(2 ** attempt)


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--image", type=Path, required=True)
    parser.add_argument("--chart", type=Path, required=True)
    parser.add_argument("--image-digest", required=True)
    parser.add_argument("--chart-digest", required=True)
    parser.add_argument("--publish-to", choices=[TARGET], help="explicitly enable loopback publication")
    parser.add_argument("--tls", action="store_true")
    parser.add_argument("--auth-stdin", action="store_true")
    parser.add_argument("--stop-after-image", action="store_true", help="lab recovery test, exits 75")
    args = parser.parse_args()
    release = inputs(args.image, args.chart, args.image_digest, args.chart_digest)
    if not args.publish_to:
        print(json.dumps({"mode": "offline", "app": release[0], "chart": release[1], "package": digest(release[5])}))
        return 0
    import fcntl
    with open(__file__, "rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        result = run(Registry(args.tls, args.auth_stdin), release, args.stop_after_image)
    print(json.dumps(result, sort_keys=True))
    return 75 if args.stop_after_image else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, OSError, KeyError, TypeError, tarfile.TarError) as exc:
        print("Promotion stopped:", str(exc) if type(exc) is ValueError else type(exc).__name__, file=sys.stderr)
        sys.exit(1)

#!/usr/bin/env python3
"""Fail-closed Docker Registry v2 manifest lookup for release preflight."""
import base64
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request


def request(url, headers=None, auth=None):
    req = urllib.request.Request(url, headers=headers or {})
    if auth:
        req.add_header("Authorization", auth)
    try:
        return urllib.request.urlopen(req, timeout=20)
    except urllib.error.HTTPError as exc:
        return exc


def probe(reference):
    match = re.fullmatch(r"(?:docker\.io/)?([a-z0-9._-]+(?:/[a-z0-9._-]+)+):([^/]+)", reference)
    if not match:
        raise ValueError("reference must be docker.io/owner/repository:tag")
    repository, tag = match.groups()
    endpoint = f"https://registry-1.docker.io/v2/{repository}/manifests/{urllib.parse.quote(tag, safe='') }"
    accept = ", ".join((
        "application/vnd.oci.image.index.v1+json",
        "application/vnd.docker.distribution.manifest.list.v2+json",
        "application/vnd.oci.image.manifest.v1+json",
        "application/vnd.docker.distribution.manifest.v2+json",
        "application/vnd.cncf.helm.config.v1+json",
    ))
    response = request(endpoint, {"Accept": accept})
    if response.code == 401:
        challenge = response.headers.get("WWW-Authenticate", "")
        bearer = re.fullmatch(r'Bearer\s+(.+)', challenge, re.I)
        if not bearer:
            raise RuntimeError("registry authentication challenge is missing or unsupported")
        params = dict(re.findall(r'(\w+)="([^"]+)"', bearer.group(1)))
        if not {"realm", "service", "scope"}.issubset(params):
            raise RuntimeError("registry bearer challenge is malformed")
        query = urllib.parse.urlencode({"service": params["service"], "scope": params["scope"]})
        token_url = params["realm"] + ("&" if "?" in params["realm"] else "?") + query
        username, password = os.getenv("DOCKERHUB_USERNAME", ""), os.getenv("DOCKERHUB_TOKEN", "")
        basic = None
        if username and password:
            basic = "Basic " + base64.b64encode(f"{username}:{password}".encode()).decode()
        token_response = request(token_url, auth=basic)
        if token_response.code != 200:
            raise RuntimeError(f"registry token request failed with HTTP {token_response.code}")
        token_payload = json.load(token_response)
        token = token_payload.get("token") or token_payload.get("access_token")
        if not token:
            raise RuntimeError("registry token response contains no token")
        response = request(endpoint, {"Accept": accept}, "Bearer " + token)
    if response.code == 404:
        try:
            payload = json.load(response)
        except (ValueError, json.JSONDecodeError) as exc:
            raise RuntimeError("registry returned an unparseable 404; refusing to treat it as absent") from exc
        codes = {item.get("code") for item in payload.get("errors", []) if isinstance(item, dict)}
        if "MANIFEST_UNKNOWN" in codes:
            return {"state": "missing", "reference": reference}
        raise RuntimeError(f"registry 404 is not MANIFEST_UNKNOWN: {sorted(map(str, codes))}")
    if response.code != 200:
        raise RuntimeError(f"registry manifest lookup failed with HTTP {response.code}")
    body = response.read()
    digest = response.headers.get("Docker-Content-Digest", "")
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
        raise RuntimeError("registry response has no valid Docker-Content-Digest")
    document = json.loads(body)
    if not isinstance(document, dict) or "schemaVersion" not in document:
        raise RuntimeError("registry returned an invalid manifest")
    return {"state": "present", "reference": reference, "digest": digest,
            "mediaType": document.get("mediaType", "")}


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: registry_probe.py docker.io/owner/repo:tag")
    try:
        result = probe(sys.argv[1])
        print(json.dumps(result, sort_keys=True))
    except Exception as exc:
        print(f"registry preflight failed closed: {exc}", file=sys.stderr)
        raise SystemExit(1)

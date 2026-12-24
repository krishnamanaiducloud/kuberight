#!/usr/bin/env python3
"""Compare durable records across every ready replica before and after replacement.

For a quiet, seeded lab with at most 100 records of each kind. Uses the
operator's Kubernetes pod proxy permission. No application or cluster writes.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import time


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--release", default="kuberight")
    parser.add_argument("--revision", required=True, help="Expected /version commit")
    parser.add_argument("--before", type=Path, help="Earlier successful JSON result")
    args = parser.parse_args()
    for label in (args.namespace, args.release):
        require(re.fullmatch(r"[a-z0-9]([-a-z0-9]*[a-z0-9])?", label), "Invalid label")

    def read(*command):
        for attempt in range(3):
            try:
                result = subprocess.run(
                    ["kubectl", "--context", args.context, "--namespace", args.namespace,
                     "--request-timeout=25s", "get", *command],
                    capture_output=True, check=True, timeout=35,
                )
                return json.loads(result.stdout)
            except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
                if attempt == 2:
                    raise
                time.sleep(2)

    selector = f"app.kubernetes.io/instance={args.release},app.kubernetes.io/component=server"
    # A Deployment can report Available while the previous ReplicaSet is
    # draining. Wait for deletion instead of silently filtering old pods out.
    deadline = time.monotonic() + 120
    while True:
        pods = read("pods", "-l", selector, "-o", "json")["items"]
        if len(pods) >= 2 and all(
            not p["metadata"].get("deletionTimestamp") and
            any(c["type"] == "Ready" and c["status"] == "True"
                for c in p["status"].get("conditions", [])) for p in pods
        ):
            break
        require(time.monotonic() < deadline, "API pods did not finish rolling within 120s")
        time.sleep(2)
    require(len(pods) >= 2, "Need at least two API replicas")
    records = {}
    uids = []
    for pod in pods:
        name = pod["metadata"]["name"]
        require(not pod["metadata"].get("deletionTimestamp"), "Rollout still in progress")
        require(any(c["type"] == "Ready" and c["status"] == "True"
                    for c in pod["status"]["conditions"]), f"{name} is not Ready")
        uids.append(pod["metadata"]["uid"])
        prefix = f"/api/v1/namespaces/{args.namespace}/pods/http:{name}:8080/proxy/api/v1/"
        version = read("--raw", prefix + "version")
        require(version["commit"] == args.revision, f"Unexpected build on {name}")
        for resource in ("fleet/schedules", "fleet/scans", "recommendations", "audit"):
            page = read("--raw", prefix + resource + "?page=1&pageSize=100")
            ids = [item["id"] for item in page["items"]]
            require(0 < len(ids) == len(set(ids)) == page["pagination"]["total"],
                    f"{name} needs a non-empty, unique, single page for {resource}")
            digest = hashlib.sha256(json.dumps(sorted(ids)).encode()).hexdigest()
            summary = {"count": len(ids), "id_sha256": digest}
            require(records.setdefault(resource, summary) == summary,
                    f"Record IDs differ for {resource} across pods")
    result = {"namespace": args.namespace, "release": args.release,
              "revision": args.revision, "pod_uids": sorted(uids), "records": records}
    if args.before:
        previous = json.loads(args.before.read_text(encoding="utf-8"))
        for key in ("namespace", "release", "records"):
            require(previous[key] == result[key], f"{key} changed across rollout")
        require(set(previous["pod_uids"]).isdisjoint(uids), "Old pod still present")
        result["replacement_verified"] = True
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()

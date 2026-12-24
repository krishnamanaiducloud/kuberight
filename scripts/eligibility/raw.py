"""Capture native Prometheus samples for offline, read-only eligibility audits."""
import hashlib
import ipaddress
import json
import math
import re
from bisect import bisect_right
from collections import defaultdict
from datetime import datetime
from urllib.parse import urlencode, urlsplit
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler

STEP = 15
RATE = 120
LOOKBACK = 300
IDENTITY = ("namespace", "kind", "workload", "container")
CPU = "container_cpu_usage_seconds_total"
MEMORY = "container_memory_working_set_bytes"
PERIOD = "container_cpu_cfs_periods_total"
THROTTLED = "container_cpu_cfs_throttled_periods_total"
OOM = "container_oom_events_total"
COUNTER = "kube_pod_container_status_restarts_total"
REASON = "kube_pod_container_status_last_terminated_reason"
TERMINAL = "kube_pod_container_status_terminated_reason"
FINISHED = "kube_pod_container_status_last_terminated_timestamp"
EXIT = "kube_pod_container_status_last_terminated_exitcode"
FAMILIES = (
    "kube_pod_owner", "kube_replicaset_owner", "kube_job_owner",
    "kube_pod_created", "kube_pod_start_time", "kube_pod_status_phase",
    "kube_pod_container_resource_requests", "kube_pod_container_resource_limits",
    COUNTER, REASON, TERMINAL, FINISHED, EXIT, CPU, MEMORY, THROTTLED, PERIOD, OOM,
)
UID_PATH = re.compile(r"pod([a-f0-9]{8}[-_][a-f0-9]{4}[-_][a-f0-9]{4}[-_][a-f0-9]{4}[-_][a-f0-9]{12})(?:[./]|$)")


def epoch(text):
    date = datetime.fromisoformat(text.replace("Z", "+00:00"))
    if date.tzinfo is None or date.microsecond:
        raise ValueError("expected a whole-second timestamp with time zone")
    return int(date.timestamp())


def read_decisions(folder):
    """Bind API decisions to the captured inventory, including failures."""
    digest = hashlib.sha256()

    def read(path):
        raw = path.read_bytes()
        digest.update(path.name.encode() + b"\0" + hashlib.sha256(raw).digest())
        return json.loads(raw)

    cases = []
    seen = set()
    for item in read(folder / "inventory.json"):
        name = item["workload"]
        if not re.fullmatch("[a-z0-9][a-z0-9.-]*", name) or name in seen or name == "inventory":
            raise ValueError(f"invalid or ambiguous decision filename for {name!r}")
        seen.add(name)
        path = folder / (name + ".json")
        decision = read(path) if path.exists() else {}
        request = decision.get("request", {})
        if decision and any(request.get(k) != item[k] for k in IDENTITY):
            raise ValueError(f"request and inventory disagree for {name}")
        result = decision.get("result", {}) if decision.get("http") == 200 else {}
        if result:
            rec = result["recommendation"]
            proof = rec["provenance"]
            if not item["uid"] or proof["workloadUid"] != item["uid"] or any(
                    rec[k] != item[k] for k in IDENTITY):
                raise ValueError(f"stale decision for {name}")
            start, end = (epoch(proof[k]) for k in ("observationStart", "observationEnd"))
            if (result["step"] != "15s" or result["window"] not in ("1h", "1h0m0s")
                    or not 0 <= end - start <= 3600 or not result["dryRun"]):
                raise ValueError(f"expected a 1h dry run at 15s for {name}")
        cases.append((item, request.get("criticality", "normal"), decision.get("http"), result))
    if not cases:
        raise ValueError("empty inventory")
    return cases, digest.hexdigest()


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ValueError("Prometheus redirects are disabled")


def collect(url, cases, digest):
    parsed = urlsplit(url)
    if (parsed.scheme != "http" or parsed.username is not None or parsed.password is not None
            or parsed.path not in ("", "/") or parsed.query or parsed.fragment
            or not ipaddress.ip_address(parsed.hostname).is_loopback or not parsed.port):
        raise ValueError("use an explicit loopback HTTP Prometheus port")
    opener = build_opener(ProxyHandler({}), NoRedirect())
    proofs = [r["recommendation"]["provenance"] for *_, r in cases if r]
    if not proofs:
        raise ValueError("no successful decision has an observation window")
    end = max(epoch(p["observationEnd"]) for p in proofs)
    length = end - min(epoch(p["observationEnd"]) - 3600 for p in proofs) + LOOKBACK + STEP
    if length > 7200:
        raise ValueError("split decisions with widely separated windows into separate captures")
    queries = ["up"]
    for ns in sorted({item["namespace"] for item, *_ in cases}):
        for metric in FAMILIES:
            selector = "namespace=" + json.dumps(ns)
            if metric == "kube_pod_status_phase":
                selector += ',phase="Running"'
            if metric.startswith("container_"):
                selector += ',container!="",container!="POD"'
            queries.append(metric + "{" + selector + "}")
    rows = []
    for selector in queries:
        query = f"{selector}[{length}s]"
        params = urlencode({"query": query, "time": end})
        with opener.open(url.rstrip("/") + "/api/v1/query?" + params, timeout=45) as response:
            payload = json.load(response)
        if (payload.get("status") != "success" or payload.get("warnings")
                or payload["data"]["resultType"] != "matrix"):
            raise ValueError(f"query failed or truncated: {query}")
        rows.extend(payload["data"]["result"])
    return dict(decisions_sha256=digest, end=end, seconds=length, selectors=queries, series=rows)


class Series:
    def __init__(self, row):
        self.labels = row["metric"]
        values = [(t, float(v)) for t, v in row["values"] if math.isfinite(float(v))]
        self.times = [t for t, _ in values]
        self.values = [v for _, v in values]

    def span(self, start, end):
        """Left-open and right-closed, like a Prometheus range selector."""
        return bisect_right(self.times, start), bisect_right(self.times, end)

    def points(self, start, end):
        a, b = self.span(start, end)
        return list(zip(self.times[a:b], self.values[a:b]))

    def latest(self, at):
        i = bisect_right(self.times, at) - 1
        if i >= 0 and self.times[i] > at - LOOKBACK:
            return self.times[i], self.values[i]
        return None, None

    def uid(self):
        match = UID_PATH.search(self.labels.get("id", ""))
        path_uid = match[1].replace("_", "-") if match else ""
        uid = self.labels.get("uid", "")
        return "conflicting-uid" if uid and path_uid and uid != path_uid else uid or path_uid

    def pair(self):
        return tuple(sorted((k, v) for k, v in self.labels.items() if k != "__name__"))


class Source:
    def __init__(self, capture):
        self.by_pod = defaultdict(list)
        self.targets = {}
        self.parents = defaultdict(list)
        self.owners = defaultdict(list)
        for row in capture["series"]:
            series = Series(row)
            labels = series.labels
            ns = labels.get("namespace")
            name = labels["__name__"]
            if name == "up":
                self.targets[(labels["job"], labels["instance"])] = series
            elif name in ("kube_replicaset_owner", "kube_job_owner"):
                key = ((ns, "ReplicaSet", labels["replicaset"]) if name == "kube_replicaset_owner"
                       else (ns, "Job", labels["job_name"]))
                self.parents[key].append(series)
            elif "pod" in labels:
                key = (ns, labels["pod"])
                self.by_pod[key].append(series)
                if name == "kube_pod_owner":
                    self.owners[ns].append(series)

    def gauge(self, series, at):
        # Do not carry a deleted KSM series past its last observed scrape.
        stamp, value = series.latest(at)
        target = self.targets.get((series.labels.get("job"), series.labels.get("instance")))
        if target and target.latest(at) != (stamp, 1):
            return None
        return value

    def owned(self, item, series, at):
        labels = series.labels
        if labels.get("owner_is_controller") != "true" or self.gauge(series, at) != 1:
            return False
        kind, name = labels["owner_kind"], labels["owner_name"]
        if (kind, name) == (item["kind"], item["workload"]):
            return True
        return any(
            parent.labels.get("owner_is_controller") == "true"
            and parent.labels["owner_kind"] == item["kind"]
            and parent.labels["owner_name"] == item["workload"]
            and self.gauge(parent, at) == 1
            for parent in self.parents.get((item["namespace"], kind, name), ())
        )

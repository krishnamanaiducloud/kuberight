"""Live Prometheus input with no lookback interpolation or UID merging."""
import bisect
import collections
import json
import math
import re
import time
import urllib.error
import urllib.parse
import urllib.request

from artifacts import check, utc

DAY = 86400
# Duration and observation cadence in seconds. Rates use a full minute at
# short cadences, longer observations use disjoint UTC-aligned buckets.
GRID = {"15m": (900, 15), "30m": (1800, 30), "1h": (3600, 60),
        "6h": (21600, 300), "12h": (43200, 300), "24h": (DAY, 300),
        "7d": (7 * DAY, 3600), "30d": (30 * DAY, DAY), "90d": (90 * DAY, DAY)}
METRICS = {
    "cpu": "container_cpu_usage_seconds_total",
    "memory": "container_memory_working_set_bytes",
    "periods": "container_cpu_cfs_periods_total",
    "throttled": "container_cpu_cfs_throttled_periods_total",
    "oom": "container_oom_events_total",
    "requests": "kube_pod_container_resource_requests",
    "limits": "kube_pod_container_resource_limits",
    "restarts": "kube_pod_container_status_restarts_total",
    "terminated": "kube_pod_container_status_last_terminated_timestamp",
    "reason": "kube_pod_container_status_last_terminated_reason",
    "created": "kube_pod_created",
    "scheduled": "kube_pod_status_scheduled_time",
    "started": "kube_pod_start_time",
    "owner": "kube_pod_owner",
    "parent": "kube_replicaset_owner",
    "job_owner": "kube_job_owner",
    "scheduled_state": "kube_pod_status_scheduled",
    "hpa": "kube_horizontalpodautoscaler_status_current_replicas",
    "desired": "kube_deployment_spec_replicas",
}
# A 5-second Prometheus scrape does not force 5-second kubelet updates.
# Reject holes spanning more than three nominal 15-second measurements.
MAX_GAP = 45
UID = re.compile(r"pod([0-9a-f]{8}(?:[_-][0-9a-f]{4}){3}[_-][0-9a-f]{12})(?:[./]|$)")


def uids(metric):
    match = UID.search(metric.get("id", ""))
    return match[1].replace("_", "-") if match else None


def duration(spec):
    units = {"y": 365 * DAY, "w": 7 * DAY, "d": DAY, "h": 3600, "m": 60, "s": 1}
    check(re.fullmatch(r"(?:[0-9]+[ywdhms])+", spec), "unknown Prometheus retention")
    total = sum(int(n) * units[u] for n, u in re.findall(r"([0-9]+)([ywdhms])", spec))
    check(total > 0, "retention not reported")
    return total


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def request(base, endpoint, **params):
    check(re.fullmatch(r"http://(?:localhost|127\.0\.0\.1):[0-9]{1,5}", base),
          "only a local loopback Prometheus port forward is accepted")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    url = base + "/api/v1/" + endpoint + "?" + urllib.parse.urlencode(params)
    for attempt in range(3):
        try:
            with opener.open(url, timeout=30) as response:
                result = json.load(response)
            check(result["status"] == "success" and not result.get("warnings"),
                  f"incomplete Prometheus response for {endpoint}")
            return result["data"]
        except (OSError, urllib.error.URLError):
            if attempt == 2:
                raise
            time.sleep(1 + attempt)


def capture(base, namespaces, end, required, *, start=None):
    """Read raw scrapes. Chunking changes transport only, never the horizon."""
    check(namespaces and all(re.fullmatch("[a-z0-9][a-z0-9-]{0,62}", n) for n in namespaces),
          "supply explicit local namespaces")
    flags = request(base, "status/flags")
    keep = duration(flags["storage.tsdb.retention.time"])
    begin = max(end - min(keep, required), start if start is not None else 0)
    check(begin < end <= time.time(), "invalid or future capture bounds")
    data = {}
    for kind, metric in METRICS.items():
        series = {}
        for left in range(begin, end, 12 * 3600):
            right = min(left + 12 * 3600, end)
            selector = '{namespace=~"' + "|".join(namespaces) + '"}'
            expr = f"{metric}{selector}[{right-left}s]"
            response = request(base, "query", query=expr, time=right)
            check(response["resultType"] == "matrix", "raw range response required")
            for row in response["result"]:
                labels = row["metric"]
                check(labels.get("namespace") in namespaces, "unexpected namespace")
                key = tuple(sorted(labels.items()))
                dest = series.setdefault(key, {"metric": labels, "values": []})["values"]
                for stamp, value in row["values"]:
                    check(left < stamp <= right and (not dest or stamp > dest[-1][0]),
                          "duplicate or out-of-window raw scrape")
                    dest.append([stamp, value])
        data[kind] = list(series.values())
    check(any(data[k] for k in ("cpu", "memory", "requests")), "no workload telemetry")
    return dict(utc_start=utc(begin), utc_end=utc(end), start=begin, end=end,
                retention_seconds=keep, requested_seconds=required,
                retention_shortfall_seconds=max(0, required - keep),
                namespaces=namespaces, endpoint=base, series=data,
                unavailable=[k for k in data if not data[k]])


def buckets(values, resource, step, end):
    """Key by the UTC right endpoint. A missing bucket has no key."""
    points = [(t, float(v)) for t, v in values if t <= end]
    check(all(a[0] < b[0] for a, b in zip(points, points[1:])), "unordered or duplicate scrapes")
    if not points:
        return {}, {}, {}
    width = max(60, step)
    times = [t for t, _ in points]
    first = math.ceil((times[0] + width) / step) * step
    series, peaks = {}, {}
    excluded = collections.Counter()
    for right in range(first, end + 1, step):
        start = right - width
        i = bisect.bisect_right(times, start) - 1
        j = bisect.bisect_right(times, right)
        sub = points[i:j]
        if (len(sub) < 2 or start - times[i] > MAX_GAP or right - times[j - 1] > MAX_GAP
                or any(b[0] - a[0] > MAX_GAP for a, b in zip(sub, sub[1:]))):
            excluded["scrape_gap"] += 1
            continue
        if any(not math.isfinite(v) or v < 0 for _, v in sub):
            excluded["invalid_value"] += 1
            continue
        if resource == "cpu":
            if any(a[1] > b[1] for a, b in zip(sub, sub[1:])):
                excluded["counter_reset"] += 1
                continue
            # Do not extrapolate from a future observation to the boundary.
            series[right] = 1000 * (sub[-1][1] - sub[0][1]) / (sub[-1][0] - sub[0][0])
            peaks[right] = 1000 * max((b[1] - a[1]) / (b[0] - a[0])
                                      for a, b in zip(sub, sub[1:]))
        else:
            # Working-set maxima in (start, right] retain transient memory spikes.
            series[right] = peaks[right] = max(v for _, v in sub[1:]) / 2**20
    return series, peaks, dict(excluded)


def contiguous(mapping, end, step, limit=10080):
    values = []
    while end in mapping and len(values) < limit:
        values.append(mapping[end])
        end -= step
    return values[::-1]


def group(name):
    for token, group_name in [
        ("rc16-steady", "steady"), ("rc16-free", "steady"), ("static", "steady"),
        ("rc16-quota", "quota"), ("idle", "nearly_idle"), ("uneven", "skewed"),
        ("hpa", "autoscaled"), ("java-api", "startup"), ("batch", "batch"),
        ("cron", "batch"), ("compute", "bursty"), ("orders", "bursty"),
        ("gc", "gc"), ("growth", "growth"), ("fault", "bounded_failure"),
    ]:
        if name == token or name.startswith(token + "-"):
            return group_name
    return "other"


def workload_key(labels):
    return tuple(labels.get(k) for k in ("namespace", "pod", "container"))


def populations(raw):
    """Use the union, including KSM-only subjects and missing resources."""
    s = raw["series"]
    subjects = collections.defaultdict(lambda: collections.defaultdict(list))
    known = set()
    for signal in ("requests", "limits", "restarts"):
        for row in s[signal]:
            m = row["metric"]
            if m.get("uid") and m.get("container"):
                known.add((*workload_key(m), m["uid"]))
    for signal in ("cpu", "memory", "periods", "throttled", "oom"):
        for row in s[signal]:
            m = row["metric"]
            if not m.get("container") or m["container"] == "POD":
                continue
            key = (*workload_key(m), uids(m), m.get("id"))
            subjects[key][signal].append(row["values"])
    for missing in known - {key[:4] for key in subjects}:
        subjects[(*missing, None)]
    parents = {(m["namespace"], m.get(field)): m.get("owner_name")
               for kind, field in (("parent", "replicaset"), ("job_owner", "job_name"))
               for row in s.get(kind, []) if (m := row["metric"]).get("owner_is_controller") == "true"}
    owners = {(m["namespace"], m.get("pod"), m.get("uid")): m.get("owner_name")
              for row in s.get("owner", []) if (m := row["metric"]).get("owner_is_controller") == "true"}
    for key in sorted(subjects, key=str):
        ns, pod, container, uid, runtime = key
        measurements = subjects[key]
        reason = None
        if key[:4] not in known or not uid or not runtime:
            reason = "missing UID-bound container evidence"
        if any(len(measurements[r]) > 1 for r in ("cpu", "memory")):
            reason = "ambiguous duplicate resource series"
        owner = owners.get((ns, pod, uid))
        top = parents.get((ns, owner)) or owner or pod
        meta = dict(namespace=ns, pod=pod, container=container, uid=uid, runtime=runtime,
                    group=group(pod), workload=f"{ns}/{top}", owner=owner, attribution_error=reason)
        yield key, meta, {k: v[0] for k, v in measurements.items() if len(v) == 1}


def cfs_status(raw, first, end):
    def extract(key):
        return [(t, float(v)) for t, v in raw.get(key, []) if first <= t <= end]
    periods, throttled = extract("periods"), extract("throttled")
    if (len(periods) < 2 or [t for t, _ in periods] != [t for t, _ in throttled]
            or periods[0][0] - first > MAX_GAP or end - periods[-1][0] > MAX_GAP):
        return "unknown"
    for seq in (periods, throttled):
        if (any(not math.isfinite(x) or x < 0 for _, x in seq)
                or any(b[1] < a[1] or b[0] - a[0] > MAX_GAP for a, b in zip(seq, seq[1:]))):
            return "unknown"
    total = periods[-1][1] - periods[0][1]
    blocked = throttled[-1][1] - throttled[0][1]
    if total <= 0 or blocked > total:
        return "unknown"
    return "throttled" if blocked else "no_observed_throttling"

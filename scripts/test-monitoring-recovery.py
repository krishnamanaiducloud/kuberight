#!/usr/bin/env python3
"""Exercise the real local image against an isolated, simulated Prometheus.

Use Linux Docker with host networking. Both test listeners bind to loopback.
No cluster credentials, workload access or actual monitoring service are used.
"""
import argparse
import http.server
import json
import re
import socket
import subprocess
import threading
import time
import urllib.request
from urllib.parse import urlsplit


class Monitoring(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if urlsplit(self.path).path != "/api/v1/query_range":
            self.send_error(404)
            return
        mode = self.server.mode
        self.server.calls += 1
        if mode == "timeout":
            time.sleep(3)
            return
        if mode in ("denied", "offline"):
            self.send_error(403 if mode == "denied" else 503)
            return
        data = {"resultType": "matrix", "result": [{"metric": {}, "values": [[int(time.time()), "1"]]}]}
        body = json.dumps({"status": "success", "data": data}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length", "0")))
        self.do_GET()


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", required=True, help="Preloaded local KubeRight image by digest")
    parser.add_argument("--revision", required=True, help="Expected application build")
    args = parser.parse_args()
    check(re.fullmatch(r"127\.0\.0\.1:\d+/[a-z0-9._/-]+/kuberight@sha256:[a-f0-9]{64}", args.image),
          "Use a preloaded local registry image pinned to its digest")
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:%d" % sock.getsockname()[1]
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def request(path):
        with client.open("http://" + addr + path, timeout=6) as response:
            return json.load(response)

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Monitoring) as upstream:
        upstream.mode, upstream.calls = "healthy", 0
        threading.Thread(target=upstream.serve_forever, daemon=True).start()
        cmd = ["docker", "run", "-d", "--pull=never", "--network=host",
               "--cap-drop=ALL", "--security-opt=no-new-privileges", "--read-only",
               "--cpus=1", "--memory=256m", "--pids-limit=80", "--no-healthcheck",
               "-e", "KUBERIGHT_LISTEN_ADDR=" + addr,
               "-e", "KUBERIGHT_INVENTORY_ENABLED=false",
               "-e", "KUBERIGHT_PROMETHEUS_DISCOVERY=false",
               "-e", "KUBERIGHT_ALLOW_INSECURE_UPSTREAMS=true",
               "-e", "KUBERIGHT_PROMETHEUS_TIMEOUT=1s",
               "-e", f"KUBERIGHT_PROMETHEUS_URL=http://127.0.0.1:{upstream.server_port}",
               args.image]
        container = subprocess.check_output(cmd, text=True, timeout=60).strip()
        try:
            deadline = time.monotonic() + 25
            while True:
                try:
                    version = request("/api/v1/version")
                    break
                except OSError:
                    if time.monotonic() > deadline:
                        raise
                    time.sleep(0.25)
            check(version["commit"] == args.revision, "Wrong application revision")
            for mode in ("healthy", "denied", "healthy", "offline", "healthy", "timeout", "healthy"):
                upstream.mode = mode
                calls = upstream.calls
                start = time.monotonic()
                response = request("/readyz")
                elapsed = time.monotonic() - start
                state = response["checks"]["usageMetrics"]
                check(response["status"] == "ready", "An optional outage broke core readiness")
                check(state == ("ready" if mode == "healthy" else "degraded"), f"{mode}: {state}")
                check(upstream.calls > calls, "Missing provider probe")
                check(elapsed < 5, "Unbounded readiness latency")
                print(json.dumps({"mode": mode, "core": response["status"], "metrics": state,
                                  "elapsed_ms": round(elapsed * 1000, 2),
                                  "queries": upstream.calls - calls}), flush=True)
        finally:
            upstream.shutdown()
            subprocess.run(["docker", "rm", "-f", container], check=True, stdout=subprocess.DEVNULL, timeout=45)


if __name__ == "__main__":
    main()

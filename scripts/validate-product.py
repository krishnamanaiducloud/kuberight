#!/usr/bin/env python3
"""Run independent local checks. Never deploy, publish, dispatch CI or approve a release."""
import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tarfile
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
PY = sys.executable
CHART = "charts/kuberight"
# Each tuple is (validation method, working directory, argv). No arbitrary commands.
GATES = {
    "preflight": [
        ("runtime", ".", ["docker", "version", "--format", "{{.Server.Version}}"]),
        ("runtime", ".", ["docker", "buildx", "version"]),
        ("registry", ".", [PY, "scripts/validate-product.py", "--probe-registry"]),
    ],
    "api": [("parity", ".", [PY, "scripts/verify-openapi-contract.py"])],
    "python": [("unittest", ".", [PY, "-m", "unittest", "discover", "-s", "scripts", "-p", "test_*.py"])],
    "go": [
        ("check", ".", ["go", "mod", "verify"]),
        ("check", ".", ["go", "vet", "./..."]),
        ("go", ".", ["go", "test", "-count=1", "-race", "-json", "./..."]),
    ],
    "build": [("binary", ".", ["go", "build", "-trimpath", "-o", "{out}/kuberight", "./cmd/kuberight"])],
    "web": [
        ("check", "web", ["npm", "ci", "--no-audit", "--no-fund"]),
        ("check", "web", ["npm", "run", "lint"]),
        ("check", "web", ["npm", "run", "typecheck"]),
        ("vitest", "web", ["node", "node_modules/vitest/vitest.mjs", "run", "--reporter=json"]),
        ("web", "web", ["npm", "run", "build"]),
    ],
    "browser": [
        ("check", "web", ["npm", "ci", "--no-audit", "--no-fund"]),
        ("web", "web", ["npm", "run", "build"]),
        ("playwright", "web", ["node", "node_modules/playwright/cli.js", "test", "--workers=1",
                                "--retries=0", "--reporter=json", "--forbid-only"]),
    ],
    "helm": [
        ("check", ".", ["helm", "lint", "--strict", CHART]),
        ("profiles", ".", [PY, "scripts/test-helm-openshift.py"]),
        ("check", ".", ["bash", "scripts/render-manifests.sh", "--check"]),
        ("archive", ".", ["helm", "package", CHART, "--destination", "{out}"]),
    ],
    "monitoring": [("monitoring", ".", ["bash", "scripts/verify-monitoring.sh"])],
    "replay": [("replay", ".", ["bash", "scripts/attribution-replay.sh"])],
    "secrets": [("secrets", ".", ["gitleaks", "dir", ".", "--redact", "--no-banner"])],
    "dependencies": [
        ("audit", "web", ["npm", "audit", "--audit-level=low", "--json"]),
        ("check", ".", ["govulncheck", "./..."]),
    ],
}
for profile in ["development", "openshift", "cluster-wide", "production",
                "openshift+cluster-wide", "production+cluster-wide",
                "production+openshift", "production+openshift+cluster-wide"]:
    args = [arg for p in profile.split("+") for arg in ("-f", f"{CHART}/profiles/{p}.yaml")]
    GATES["helm"].insert(-1, ("check", ".", ["helm", "lint", "--strict", CHART, *args]))
    GATES["helm"].insert(-1, ("render", ".", ["helm", "template", "kuberight", CHART, "-n", "kuberight", *args]))

# Work that cannot be certified using isolated source and mocked browser inputs.
OUTSTANDING = (
    "postgres-integration-and-recovery", "live-browser-and-access-boundary",
    "multiarch-runtime-provenance-sbom-and-scans", "schema-and-server-dry-run",
    "local-oci-roundtrip", "kind-install-upgrade-rollback-reinstall", "outages-and-scale",
    "bundle-integrity", "local-publisher-recovery",
)
EXTRA_TOOLS = {
    "preflight": ["kubectl", "kind", "syft", "grype", "trivy", "kubeconform"],
    "monitoring": ["promtool", "helm", "python3"],
    "replay": ["promtool", "prometheus", "go", "curl", "python3"],
    "dependencies": ["node"],
}
DYNAMIC = {"preflight", "dependencies", "browser", "secrets", "replay", "monitoring"}
COUNTED = {"go", "vitest", "playwright", "unittest", "profiles", "parity", "replay", "monitoring"}
VERSION_ARGS = {"go": ["version"], "helm": ["version", "--short"], "kubectl": ["version", "--client"],
                "kind": ["version"], "gitleaks": ["version"], "govulncheck": ["-version"],
                "kubeconform": ["-v"]}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def file_hash(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def write_json(path, data):
    temp = path.with_suffix(".tmp")
    temp.write_text(json.dumps(data, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    temp.replace(path)


def snapshot(target=None):
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=ROOT, timeout=30)
    head = git("rev-parse", "HEAD").decode().strip()
    entries = []
    for name in sorted(set(git("ls-files", "-co", "--exclude-standard", "-z").split(b"\0")) - {b""}):
        path = ROOT / os.fsdecode(name)
        require(not path.is_symlink() and path.resolve().is_relative_to(ROOT), "Unsafe source path")
        if not path.exists():
            continue  # tracked deletion
        require(path.is_file(), "Unsupported source entry: " + path.name)
        if target:
            dst = target / path.relative_to(ROOT)
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(path, dst)
            path = dst
        entries.append((os.fsdecode(name), path.stat().st_mode & 0o777, file_hash(path)))
    require(entries, "No source files found")
    return {"head": head, "source": digest(json.dumps(entries).encode()), "files": len(entries)}


def validate(kind, stdout, stderr, work, out):
    """Return observed test count and any artifacts that must survive a resume."""
    count, artifacts = 0, []
    if kind == "go":
        events = [json.loads(line) for line in stdout.splitlines() if line.strip()]
        done = {e["Package"] for e in events if e["Action"] in ("pass", "skip") and not e.get("Test")}
        started = {e["Package"] for e in events if e["Action"] == "start"}
        require(started and started == done, "Incomplete Go package results")
        require(not any(e["Action"] in ("skip", "fail") and e.get("Test") for e in events), "Skipped or failed Go tests")
        count = sum(1 for e in events if e["Action"] == "pass" and e.get("Test"))
    elif kind == "vitest":
        report = json.loads(stdout)
        count = report["numPassedTests"]
        require(report["success"] and report["numTotalTests"] == count and
                not any(report.get(k, 0) for k in ("numPendingTests", "numFailedTests", "numTodoTests")),
                "Incomplete or skipped Vitest results")
        tests = [t for suite in report["testResults"] for t in suite["assertionResults"]]
        require(len(tests) == count and all(t["status"] == "passed" for t in tests), "Vitest case count mismatch")
    elif kind == "playwright":
        report = json.loads(stdout)
        stats = report["stats"]
        count = stats["expected"]
        require(not report["errors"] and all(stats[k] == 0 for k in ("flaky", "skipped", "unexpected")), "Browser failures/skips")
        def cases(suites):
            for suite in suites:
                yield from cases(suite.get("suites", []))
                for spec in suite.get("specs", []):
                    yield from spec["tests"]
        tests = list(cases(report["suites"]))
        require(len(tests) == count and all(t["expectedStatus"] == "passed" and
                [r["status"] for r in t["results"]] == ["passed"] for t in tests), "Incomplete browser cases")
        require({t["projectName"] for t in tests} == {"mobile-chromium", "desktop-chromium"}, "Missing viewport")
    elif kind == "unittest":
        m = re.search(r"Ran (\d+) tests? in ", stderr)
        require(m and stderr.strip().endswith("OK"), "Missing, failed, or skipped Python tests")
        count = int(m[1])
    elif kind == "parity":
        m = re.search(r"OpenAPI parity verified: (\d+) operations, (\d+) dashboard endpoints, (\d+) critical schemas", stdout)
        require(m and min(map(int, m.groups())) > 0, "Incomplete API parity report")
        count = sum(map(int, m.groups()))
    elif kind == "profiles":
        count = sum(line.endswith("passed") for line in stdout.splitlines())
        require(count >= 4 and "OpenCost cleartext HTTP" in stdout, "Missing chart regressions")
    elif kind == "monitoring":
        m = re.search(r"(\d+) dashboard queries, (\d+) panels", stdout)
        require(m and int(m[2]) and "monitoring verification passed" in stdout, "Incomplete monitoring report")
        count = int(m[1])
    elif kind == "replay":
        require("--- SKIP" not in stdout and "--- FAIL" not in stdout, "Incomplete replay")
        count = stdout.count("--- PASS:")
    elif kind == "render":
        require("\nkind: Deployment\n" in stdout and "\nkind: Service\n" in stdout, "Empty chart render")
    elif kind == "archive":
        artifacts = list(out.glob("*.tgz"))
        require(len(artifacts) == 1, "Expected one chart archive")
        with tarfile.open(artifacts[0]) as archive:
            names = set(archive.getnames())
            require({"kuberight/Chart.yaml", "kuberight/values.schema.json",
                     "kuberight/templates/deployment.yaml", "kuberight/templates/migration-job.yaml"} <= names,
                    "Incomplete chart archive")
            require(all(n.startswith("kuberight/") and ".." not in Path(n).parts for n in names), "Unsafe archive path")
    elif kind == "binary":
        artifacts = [out / "kuberight"]
    elif kind == "web":
        require((work / "dist/index.html").stat().st_size > 0, "No built dashboard")
        shutil.make_archive(str(out / "dashboard"), "zip", work / "dist")
        artifacts = [out / "dashboard.zip"]
    elif kind == "audit":
        meta = json.loads(stdout)["metadata"]
        require(meta["dependencies"]["total"] > 0 and meta["vulnerabilities"]["total"] == 0, "Incomplete or nonzero dependency audit")
    elif kind == "secrets":
        text = stdout + stderr
        require(re.search(r"scanned ~?[1-9]\d* bytes", text) and "no leaks found" in text, "Missing secret scan results")
    elif kind in ("runtime", "registry"):
        require(stdout.strip(), "No preflight result")
    elif kind != "check":
        raise ValueError("Unknown validation method")
    if kind in COUNTED:
        require(isinstance(count, int) and count > 0, "No tests discovered")
    require(all(p.stat().st_size > 0 for p in artifacts), "Empty artifact")
    return count, artifacts

def clean_env():
    allowed = ("PATH", "HOME", "SystemRoot", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "USERPROFILE",
               "PATHEXT", "COMSPEC", "LANG", "PLAYWRIGHT_BROWSERS_PATH")
    return {**{k: os.environ[k] for k in allowed if k in os.environ},
            "CI": "1", "PYTHONDONTWRITEBYTECODE": "1", "KUBECONFIG": os.devnull,
            "GOTOOLCHAIN": "local", "GOENV": "off", "GOWORK": "off",
            "KUBERIGHT_E2E_SERVER": "preview", "DOCKER_HOST": "unix:///var/run/docker.sock",
            "NPM_CONFIG_USERCONFIG": os.devnull, "NPM_CONFIG_UPDATE_NOTIFIER": "false"}


def redact(text):
    return "\n".join("[REDACTED]" if re.search(
        r"(?i)(authorization|password|bearer\s|token[=:]|secret[=:]|://[^/\s]*@|private key|gh[pousr]_|AKIA[A-Z0-9]{16})", line
    ) else line for line in text.splitlines()) + "\n"


def run(argv, cwd, env, timeout):
    proc = subprocess.Popen(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, start_new_session=os.name == "posix")
    try:
        out, err = proc.communicate(timeout=timeout)
        code = proc.returncode
    except (subprocess.TimeoutExpired, KeyboardInterrupt) as exc:
        if os.name == "posix":
            os.killpg(proc.pid, signal.SIGKILL)
        else:
            subprocess.run(["taskkill.exe", "/PID", str(proc.pid), "/T", "/F"], capture_output=True, timeout=10)
            proc.kill()
        out, err = proc.communicate(timeout=10)
        if isinstance(exc, KeyboardInterrupt):
            raise
        code = 124
    return code, out.decode(errors="replace"), err.decode(errors="replace")


def versions(gate, env):
    tools = sorted({a[0] for _, _, a in GATES[gate]} | set(EXTRA_TOOLS.get(gate, [])))
    result = {}
    for tool in tools:
        path = shutil.which(tool)
        if not path and tool == "python3":
            path = PY
        if not path:
            result[tool] = {"error": "not on PATH"}
            continue
        try:
            code, out, err = run([path, *VERSION_ARGS.get(tool, ["--version"])], ROOT, env, 15)
            version = (out or err).strip().splitlines()
            require(code == 0 and version, "version probe failed")
            if tool == "go":
                pin = re.search(r"(?m)^go (\S+)", (ROOT / "go.mod").read_text())[1]
                require("go" + pin + " " in version[0], "expected Go " + pin)
            if tool == "node":
                require(int(version[0].lstrip("v").split(".")[0]) >= 24, "Node 24+ required")
            result[tool] = {"version": version[0], "path": path, "sha256": file_hash(Path(path))}
        except (ValueError, OSError, subprocess.SubprocessError) as error:
            result[tool] = {"error": str(error)}
    return result


def reusable(entry, fingerprint, state, steps):
    try:
        if entry["fingerprint"] != fingerprint or entry["status"] != "passed":
            return False
        report = (state / entry["report"]).resolve()
        if not report.is_relative_to(state) or file_hash(report) != entry["sha256"]:
            return False
        data = json.loads(report.read_text(encoding="utf-8"))
        require(data["fingerprint"] == fingerprint and data["status"] == "passed", "Invalid report")
        require(len(data["commands"]) == len(steps) > 0, "Missing commands")
        for command, step in zip(data["commands"], steps):
            require(command["exit_code"] == 0 and command["validated"] and command["kind"] == step[0], "Failed command")
            require(command["cwd"] == step[1] and command["argv"] == [
                arg.replace("{out}", str(report.parent)) for arg in step[2]
            ], "Command changed")
            if command["kind"] in COUNTED:
                require(command["tests"] > 0, "Missing test count")
            require(command["evidence"], "No evidence")
            for name, expected in command["evidence"].items():
                path = (report.parent / name).resolve()
                require(path.is_relative_to(report.parent) and file_hash(path) == expected, "Stale artifact")
        return True
    except (OSError, KeyError, TypeError, ValueError):
        return False


def execute(name, out, source, tools, fingerprint, timeout):
    record = {"gate": name, "source": source, "tools": tools, "fingerprint": fingerprint,
              "commands": [], "status": "running", "test_count": 0, "started": time.time()}
    out.mkdir(parents=True)
    report = out / "result.json"
    write_json(report, record)
    try:
        require(shutil.disk_usage(out).free >= 512 * 1024**2, "Less than 512 MiB free in evidence filesystem")
        missing = [key for key, value in tools.items() if "error" in value]
        require(not missing, "Missing or incompatible tools: " + ", ".join(missing))
        with tempfile.TemporaryDirectory(dir=out) as tmp:
            scratch = Path(tmp)
            tree = scratch / "source"
            require(snapshot(tree) == source, "Source changed during snapshot")
            env = dict(clean_env(), KUBERIGHT_TEST_OUTPUT_DIR=str(out / "browser"),
                       GOCACHE=str(scratch / "go-cache"), GOMODCACHE=str(scratch / "go-mod"),
                       NPM_CONFIG_CACHE=str(scratch / "npm-cache"))
            for idx, (kind, cwd, args) in enumerate(GATES[name]):
                argv = [a.replace("{out}", str(out)) for a in args]
                command = {"kind": kind, "argv": argv, "cwd": cwd, "timeout_seconds": timeout,
                           "exit_code": None, "validated": False, "tests": 0, "evidence": {}}
                record["commands"].append(command)
                write_json(report, record)
                start = time.monotonic()
                code, stdout, stderr = run(argv, tree / cwd, env, timeout)
                log = out / f"{idx:02d}-{kind}.log"
                log.write_text(redact(stdout) + "\n--- stderr ---\n" + redact(stderr), encoding="utf-8")
                command.update(exit_code=code, elapsed_seconds=round(time.monotonic() - start, 3),
                               evidence={log.name: file_hash(log)})
                require(code == 0, "Timeout" if code == 124 else f"{kind} exited {code}")
                count, artifacts = validate(kind, stdout, stderr, tree / cwd, out)
                command["evidence"].update({p.name: file_hash(p) for p in artifacts})
                command.update(validated=True, tests=count)
                record["test_count"] += count
                write_json(report, record)
        require(snapshot() == source, "Source changed during validation")
        record["status"] = "passed"
    except (OSError, KeyError, ValueError, TypeError, subprocess.SubprocessError, tarfile.TarError) as error:
        record.update(status="failed", error=redact(str(error)).strip())
    record["finished"] = time.time()
    write_json(report, record)
    return record


def probe_registry():
    # Fixed loopback origin, no redirects, no credential forwarding, no writes.
    conn = http.client.HTTPConnection("127.0.0.1", 5000, timeout=5)
    try:
        conn.request("GET", "/v2/")
        response = conn.getresponse()
        require(response.status == 200 and response.getheader("Docker-Distribution-Api-Version") == "registry/2.0",
                "No unauthenticated local distribution v2 endpoint on port 5000")
        print("Loopback registry v2 reachable")
    finally:
        conn.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    choices = parser.add_mutually_exclusive_group()
    choices.add_argument("--all", action="store_true")
    choices.add_argument("--gate", choices=list(GATES), action="append")
    choices.add_argument("--list", action="store_true")
    choices.add_argument("--probe-registry", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--resume", action="store_true")
    parser.add_argument("--state", type=Path, default=Path.home() / ".local/state/kuberight/validation")
    parser.add_argument("--timeout", type=int, default=1200, help="per-command seconds")
    args = parser.parse_args()
    if args.list:
        print("\n".join(GATES))
        return 0
    if args.probe_registry:
        probe_registry()
        return 0
    require(0 < args.timeout <= 7200, "Timeout must be 1–7200 seconds")
    state = args.state.resolve()
    require(not state.is_relative_to(ROOT), "Evidence must be outside the repository")
    os.umask(0o077)
    state.mkdir(parents=True, exist_ok=True)
    require(os.name == "nt" or state.stat().st_mode & 0o077 == 0, "Use a private (0700) state directory")
    print(f"Evidence: {state}", flush=True)
    lock = (state / ".lock").open("a+b")
    if os.name == "posix":
        import fcntl
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    else:
        import msvcrt
        lock.seek(0)
        msvcrt.locking(lock.fileno(), msvcrt.LK_NBLCK, 1)
    progress = state / "progress.json"
    previous = json.loads(progress.read_text(encoding="utf-8")) if args.resume and progress.exists() else {}
    selected = list(GATES) if args.all else list(dict.fromkeys(args.gate or previous.get("selected", [])))
    require(selected and all(g in GATES for g in selected), "Choose --gate NAME, --all, or --resume with existing state")
    full = args.all or (not args.gate and previous.get("full", False))
    if full:
        selected = list(GATES)
    source = snapshot()
    summary = {"selected": selected, "full": full, "source": source, "results": {},
               "unverified": list(OUTSTANDING) + [g for g in GATES if g not in selected],
               "release_approved": False, "status": "running"}
    run_dir = Path(tempfile.mkdtemp(prefix=time.strftime("%Y%m%d-%H%M%S-"), dir=state))
    env = clean_env()
    inventory = {name: versions(name, env) for name in selected}
    summary["free_bytes"] = shutil.disk_usage(state).free
    summary["tools"] = inventory
    write_json(progress, summary)
    for name in selected:
        steps, tools = GATES[name], inventory[name]
        fp = digest(json.dumps([source, tools, steps, args.timeout, env, sys.version], sort_keys=True).encode())
        prior = previous.get("results", {}).get(name, {})
        if name not in DYNAMIC and reusable(prior, fp, state, steps):
            summary["results"][name] = prior
            print(name, "reused")
        else:
            out = run_dir / name
            summary["results"][name] = {"status": "running", "report": str((out / "result.json").relative_to(state))}
            write_json(progress, summary)
            record = execute(name, out, source, tools, fp, args.timeout)
            summary["results"][name].update(status=record["status"], fingerprint=fp, test_count=record["test_count"],
                                           sha256=file_hash(out / "result.json"))
            print(name, record["status"], record.get("error", ""), flush=True)
        write_json(progress, summary)
    failed = any(r["status"] != "passed" for r in summary["results"].values())
    summary["status"] = "failed" if failed else "incomplete" if full else "selected-checks-passed"
    if snapshot() != source:
        summary.update(status="source-changed", results={})
        failed = True
    write_json(progress, summary)
    write_json(run_dir / "summary.json", summary)
    print(summary["status"], "— no release approval")
    lock.close()
    return 1 if failed else 2 if full else 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        print(redact(str(exc)), file=sys.stderr)
        raise SystemExit(1)

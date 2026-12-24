"""Integrity, provenance, and the offline forecast process (stdlib only)."""
import hashlib
import json
import os
import platform
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
from datetime import datetime, timezone

ROOT = Path(__file__).resolve().parents[2]
BASELINE = "9e5854d7b86b6a9c8a6b9608e53febbbafe15989"
SCHEMA = 1


def check(ok, why):
    if not ok:
        raise ValueError(why)


def utc(epoch):
    return datetime.fromtimestamp(epoch, timezone.utc).isoformat()


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        while block := f.read(1024 * 1024):
            h.update(block)
    return h.hexdigest()


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT)


def fingerprint():
    paths = [ROOT / "go.mod", ROOT / "go.sum"]
    for pattern in ("cmd/forecast-validation/*.go", "internal/forecast/*.go",
                    "scripts/forecast_validation/*.py"):
        paths += sorted(ROOT.glob(pattern))
    return {str(p.relative_to(ROOT)): digest(p) for p in paths}


def encode(obj):
    return json.dumps(obj, allow_nan=False, sort_keys=True, separators=(",", ":"))


class Archive:
    """One immutable output per run. Nothing is inferred from directory contents."""

    def __init__(self, directory, run_id, mode):
        self.path = Path(directory).resolve()
        check(self.path != ROOT and ROOT not in self.path.parents, "store evidence outside Git")
        check(re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,99}", run_id), "invalid run ID")
        self.meta = dict(version=SCHEMA, run_id=run_id, mode=mode)
        self.files = {}

    def create(self):
        self.path.mkdir(mode=0o700, parents=True, exist_ok=True)
        check(not any(self.path.iterdir()), "output already contains evidence; use verify")
        sources = fingerprint()
        revision, modified = None, None
        if (ROOT / ".git").exists():
            revision = git("rev-parse", "HEAD").decode().strip()
            modified = bool(git("status", "--porcelain", "--", *sources))
        self.meta.update(commit=revision, source_differs_from_commit=modified,
                         python=platform.python_version(),
                         go=subprocess.check_output(["go", "version"], cwd=ROOT, text=True).strip(),
                         engine_sources=sources, created=utc(datetime.now().timestamp()))

    def save(self, name, obj):
        check(name not in self.files and Path(name).name == name, "duplicate or unsafe artifact")
        p = self.path / name
        with p.open("x", encoding="utf-8") as f:
            f.write(encode(dict(**self.identity(), data=obj)) + "\n")
        self.files[name] = digest(p)

    def identity(self):
        return {k: self.meta[k] for k in ("run_id", "mode", "version")}

    def load(self, name):
        check(name in self.files and Path(name).name == name, f"untracked input {name}")
        p = self.path / name
        check(not p.is_symlink() and p.is_file(), f"missing input {name}")
        check(digest(p) == self.files[name], f"stale input {name}")
        record = json.loads(p.read_bytes())
        check(all(record[k] == v for k, v in self.identity().items()), f"wrong run or mode {name}")
        return record["data"]

    def finalize(self):
        self.meta["files"] = self.files
        self.meta["completed"] = utc(datetime.now().timestamp())
        p = self.path / "manifest.json"
        p.write_text(json.dumps(self.meta, indent=2, allow_nan=False) + "\n")
        (self.path / "manifest.sha256").write_text(digest(p) + "\n")

    def verify(self, *, same_source=True):
        p = self.path / "manifest.json"
        check(not p.is_symlink() and not (self.path / "manifest.sha256").is_symlink(),
              "manifest must be a regular local file")
        check(digest(p) == (self.path / "manifest.sha256").read_text().strip(),
              "manifest digest mismatch")
        meta = json.loads(p.read_bytes())
        check(all(meta[k] == v for k, v in self.identity().items()), "wrong run, mode or schema")
        if same_source:
            check(meta["engine_sources"] == fingerprint(), "engine or evaluator changed")
        self.meta = meta
        self.files = meta["files"]
        needed = {"declaration.json", "plan.json", "cases.json"}
        if self.meta["mode"] != "freeze":
            needed.update(("summary.json", "forecast-gates.json"))
        if self.meta["mode"] != "run" or self.meta["live"]:
            needed.add("raw.json")
        check(needed <= set(self.files), "missing required evidence or run declaration")
        expected = {"manifest.json", "manifest.sha256", *self.files}
        check(expected == {p.name for p in self.path.iterdir()}, "missing or untracked input")
        for name in self.files:
            self.load(name)
        if "external" in self.meta:
            external = self.meta["external"]
            check(digest(Path(external["path"])) == external["sha256"],
                  "external data missing or changed")
        if "source" in self.meta:
            source = self.meta["source"]
            parent = Archive(source["path"], source["run_id"], source["mode"])
            check((self.meta["mode"], source["mode"]) in (("score", "freeze"), ("replay", "run"))
                  and self.path != parent.path,
                  "unexpected input mode")
            check(digest(parent.path / "manifest.json") == source["sha256"],
                  "source manifest missing or changed")
            parent.verify(same_source=False)
        return self


class Engine:
    """Only past values are sent to the engine. The scorer owns all labels."""

    def __init__(self, *, old=False):
        self.work = tempfile.TemporaryDirectory()
        tmp = Path(self.work.name)
        location = ROOT
        if old:
            check((ROOT / ".git").exists(), "--rc15 requires Git history at the pinned revision")
            location = tmp / "baseline"
            # Copy only the engine from the exact reviewed revision. Do not execute
            # scripts or extract any user-supplied archive.
            for name in ["go.mod", "go.sum", *git(
                    "ls-tree", "-r", "--name-only", BASELINE, "internal/forecast").decode().splitlines()]:
                if name.endswith("_test.go") or not name.endswith((".go", ".mod", ".sum")):
                    continue
                p = location / name
                p.parent.mkdir(parents=True, exist_ok=True)
                p.write_bytes(git("show", BASELINE + ":" + name))
            (location / "cmd/forecast-validation").mkdir(parents=True)
            shutil.copy(ROOT / "cmd/forecast-validation/main.go", location / "cmd/forecast-validation")
        exe = tmp / "forecast"
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-o", str(exe),
                        "./cmd/forecast-validation"], cwd=location, check=True, timeout=180,
                       env={**os.environ, "GOMAXPROCS": "2"})
        self.exe_digest = digest(exe)
        self.proc = subprocess.Popen([exe], text=True, stdin=subprocess.PIPE,
                                     stdout=subprocess.PIPE, env={**os.environ, "GOMAXPROCS": "2"})

    def query(self, **payload):
        self.proc.stdin.write(encode(payload) + "\n")
        self.proc.stdin.flush()
        line = self.proc.stdout.readline()
        check(line, "forecast process failed; check its stderr")
        return json.loads(line)

    def __enter__(self):
        return self

    def __exit__(self, kind, error, traceback):
        try:
            self.proc.stdin.close()
            self.proc.stdout.close()
            try:
                status = self.proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()
                raise
            if status and kind is None:
                raise RuntimeError("forecast process failed")
        finally:
            self.work.cleanup()

#!/usr/bin/env python3
"""Run a local accuracy campaign. No remote publishing, credentials or Git writes."""
import argparse
import datetime as dt
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile

from accuracy_lab import capture, inspect_lab

ROOT = Path(__file__).resolve().parents[1]
STAGES = ('source', 'checks', 'build', 'security', 'registry', 'install',
          'browsers', 'measure', 'treatment')
DEPENDENCIES = {
    'security': ('build',), 'registry': ('build',),
    'install': ('checks', 'security', 'registry'),
    'browsers': ('install',), 'measure': ('install',), 'treatment': ('measure', 'browsers'),
}


def now():
    return dt.datetime.now(dt.timezone.utc).isoformat()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def subjects(inventory):
    # The HPA may change desired replicas while retaining workload identity.
    # Persist the observed replica count separately at each live boundary.
    return [{k: v for k, v in row.items() if k != 'replicas'} for row in inventory]


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for data in iter(lambda: f.read(1 << 20), b''):
            h.update(data)
    return h.hexdigest()


def hashes(folder):
    result = {}
    for path in sorted(folder.rglob('*')):
        require(not path.is_symlink(), 'Evidence links are not allowed')
        if path.is_file():
            result[str(path.relative_to(folder))] = digest(path)
    return result


def save(path, data):
    with tempfile.NamedTemporaryFile(mode='w', dir=path.parent, delete=False) as tmp:
        json.dump(data, tmp, indent=2, sort_keys=True)
        tmp.flush()
        os.fsync(tmp.fileno())
    os.replace(tmp.name, path)


def checked(args):
    return subprocess.check_output(args, cwd=ROOT, text=True, timeout=60).strip()


def invoke(argv, env, folder, seconds=1800):
    """End the entire stage on timeout, including browser/server descendants."""
    with (folder / 'run.log').open('ab') as log:
        task = subprocess.Popen(argv, cwd=ROOT, env=env, stdin=subprocess.DEVNULL,
                                stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
        try:
            code = task.wait(timeout=seconds)
        except BaseException:
            os.killpg(task.pid, signal.SIGTERM)
            try:
                task.wait(timeout=10)
            except subprocess.TimeoutExpired:
                os.killpg(task.pid, signal.SIGKILL)
                task.wait()
            raise
        require(code == 0, f'{Path(argv[0]).name} exited {code}. See {log.name}')


class Journal:
    def __init__(self, state, identity, resume):
        self.state = state
        self.path = state / 'run.json'
        require(resume == self.path.exists(), 'Use --resume for an existing run, or a fresh directory')
        if resume:
            self.data = json.loads(self.path.read_text())
            require(self.data['identity'] == identity, 'Run inputs or cluster identity changed')
            for name, stage in self.data['stages'].items():
                require(name in STAGES, 'Unknown stage')
                if stage['status'] == 'passed':
                    directory = self.directory(name)
                    require(directory.is_dir() and stage['files'] and hashes(directory) == stage['files'],
                            f'Missing or changed evidence for {name}')
        else:
            self.data = dict(identity=identity, started=now(), stages={}, attempts=[])
            save(self.path, self.data)

    def directory(self, name):
        path = self.state / self.data['stages'][name]['directory']
        require(path.parent == self.state and path.name.startswith(name + '-') and not path.is_symlink(),
                'Unsafe stage path')
        return path

    def passed(self, name):
        return self.data['stages'].get(name, {}).get('status') == 'passed'

    def stage(self, name, execute):
        if self.passed(name):
            print('Verified prior evidence for', name, flush=True)
            return
        if name in self.data['stages']:
            self.data['attempts'].append(self.data['stages'][name])
        record = self.data['stages'][name] = dict(name=name, started=now(), status='blocked')
        missing = [key for key in DEPENDENCIES.get(name, ('source',) if name != 'source' else ())
                   if not self.passed(key)]
        if missing:
            record['missing'] = missing
            save(self.path, self.data)
            return
        directory = Path(tempfile.mkdtemp(dir=self.state, prefix=name + '-'))
        record.update(directory=directory.name, status='running')
        save(self.path, self.data)
        print('Starting', name, now(), flush=True)
        try:
            extra = execute(name, directory) or {}
            files = hashes(directory)
            require(files, 'Stage returned no evidence')
            record.update(files=files, result=extra, status='passed')
        except Exception as error:
            record.update(status='failed', error=str(error))
            print(name, 'failed', error, file=sys.stderr, flush=True)
        finally:
            record['ended'] = now()
            save(self.path, self.data)
        print(name, record['status'], now(), flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state', type=Path, required=True)
    parser.add_argument('--run-id', required=True)
    parser.add_argument('--lab', type=Path, required=True, help='Private fixture inventory JSON')
    parser.add_argument('--adapter', type=Path, required=True, help='Reviewed local lab hooks, run with Bash')
    parser.add_argument('--input', action='append', default=[], type=Path, help='Additional frozen evidence or helper')
    parser.add_argument('--resume', action='store_true')
    parser.add_argument('--through', choices=STAGES, default=STAGES[-1])
    args = parser.parse_args()
    os.umask(0o077)
    state = args.state.resolve()
    require(not state.is_relative_to(ROOT), 'Keep evidence outside Git')
    require(re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,79}', args.run_id), 'Invalid run ID')
    state.mkdir(mode=0o700, parents=True, exist_ok=True)
    lock = (state / '.lock').open('a')
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    require(args.resume or not any(p.name != '.lock' for p in state.iterdir()), 'State must be empty')
    sha = checked(['git', 'rev-parse', 'HEAD'])
    require(not checked(['git', 'status', '--porcelain', '--untracked-files=all']), 'Use a clean checkout')
    lab = json.loads(args.lab.read_text())
    inputs = {str(p.resolve()): digest(p) for p in [args.adapter, args.lab, *args.input]}
    inventory = inspect_lab(lab)
    identity = dict(version=1, runId=args.run_id, candidate=sha, cluster=lab['uids']['kube-system'],
                    inputs=inputs, workloads=subjects(inventory))
    journal = Journal(state, identity, args.resume)

    def execute(name, directory):
        require(all(digest(Path(p)) == value for p, value in inputs.items()), 'Changed campaign input')
        require(checked(['git', 'rev-parse', 'HEAD']) == sha, 'Revision changed')
        if name == 'source':
            archive = directory / 'candidate.tar'
            checked(['git', 'archive', '--format=tar', '-o', str(archive), sha])
            with archive.open('rb') as src:
                require(subprocess.check_output(['git', 'get-tar-commit-id'], stdin=src).decode().strip() == sha,
                        'Incorrect source archive')
            return {'archive': digest(archive)}
        env = dict(os.environ, KR_RUN=args.run_id, KR_SHA=sha, KR_DIR=str(directory),
                   KR_ADAPTER=str(args.adapter.resolve()), KR_LAB=str(args.lab.resolve()),
                   KR_REGISTRY_ADDR=lab['registry'], KR_API=lab['api'], KR_PROM=lab['prometheus'],
                   PYTHONDONTWRITEBYTECODE='1')
        env.update({'KR_' + key.upper(): str(journal.directory(key)) for key in STAGES if journal.passed(key)})
        if name != 'checks':
            env.pop('KUBERIGHT_TEST_DATABASE_URL', None)
        if name in ('install', 'browsers', 'measure', 'treatment'):
            current = inspect_lab(lab)
            require(subjects(current) == subjects(inventory), 'Subjects changed since collection started')
            save(directory / 'inventory.json', current)
        if name == 'measure':
            start = dt.datetime.fromisoformat(lab['sizingStart'].replace('Z', '+00:00'))
            require(dt.datetime.now(dt.timezone.utc) >= start + dt.timedelta(minutes=62),
                    'The one-hour window plus rate warm-up has not elapsed. Resume later')
            capture(lab, current, directory, sha)
        invoke(['bash', 'scripts/accuracy-local.sh', name], env, directory,
               seconds=10800 if name == 'treatment' else 1800)
        result = json.loads((directory / 'result.json').read_text())
        require(result.get('candidate') == sha and result.get('stage') == name, 'Invalid stage receipt')
        if name == 'measure':
            result.update(collectionStart=lab['sizingStart'], collectionEnd=now())
        if name in ('build', 'registry'):
            for platform in ('amd64', 'arm64'):
                value = result[platform]
                require(re.fullmatch(r'sha256:[0-9a-f]{64}', value), 'Invalid image digest')
                if name == 'registry':
                    require(value == journal.data['stages']['build']['result'][platform], 'Registry mismatch')
        return result

    requested = STAGES[:STAGES.index(args.through) + 1]
    journal.data.update(completed=False, through=args.through)
    save(journal.path, journal.data)
    for name in requested:
        journal.stage(name, execute)
    complete = all(journal.passed(key) for key in requested)
    journal.data.update(completed=all(journal.passed(key) for key in STAGES), updated=now())
    save(journal.path, journal.data)
    return 0 if complete else 1


if __name__ == '__main__':
    sys.exit(main())

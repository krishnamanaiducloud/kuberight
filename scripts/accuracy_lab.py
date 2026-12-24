"""Read-only inventory and pinned, loopback-only API observations."""
import datetime
import json
import re
import subprocess
import time
from urllib.error import HTTPError
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler, Request

HORIZONS = {'15m': (1, '15m'), '30m': (2, '15m'), '1h': (1, '1h'), '6h': (72, '5m'),
            '12h': (144, '5m'), '24h': (288, '5m'), '7d': (168, '1h'),
            '30d': (30, '24h'), '90d': (90, '24h')}


def inspect_lab(config):
    context = config['context']
    current = subprocess.check_output(['kubectl', 'config', 'current-context'], timeout=10, text=True)
    if current.strip() != context or not re.fullmatch(r'kind-[a-z0-9-]+', context):
        raise ValueError('Select the expected local Kind context')

    def kube(*args):
        return json.loads(subprocess.check_output(
            ['kubectl', '--context', context, '--request-timeout=15s', *args, '-o', 'json'], timeout=30))

    for key in ('api', 'prometheus', 'registry'):
        scheme = '' if key == 'registry' else 'http://'
        if not re.fullmatch(scheme + r'127\.0\.0\.1:[1-9][0-9]{0,4}', config[key]):
            raise ValueError('Loopback endpoints only')
    server = kube('config', 'view', '--minify')['clusters'][0]['cluster']['server']
    if not re.fullmatch(r'https://127\.0\.0\.1:\d+', server):
        raise ValueError('External cluster refused')
    uids = {row['metadata']['name']: row['metadata']['uid'] for row in kube('get', 'ns')['items']}
    if not config['subjects'] or not config['uids'].get('kube-system') or any(
            not uid or uids.get(ns) != uid for ns, uid in config['uids'].items()):
        raise ValueError('Unverified cluster or namespace')
    rows = {}
    for ns, cases in config['subjects'].items():
        if ns not in config['uids'] or not cases:
            raise ValueError('Missing namespace UID or subjects')
        for item in kube('-n', ns, 'get', 'deployment,statefulset,job,cronjob')['items']:
            meta, kind = item['metadata'], item['kind']
            name = meta['name']
            key = kind + '/' + name
            if key not in cases:
                continue
            if name in rows or name == 'inventory' or not re.fullmatch('[a-z0-9][a-z0-9.-]*', name):
                raise ValueError('Ambiguous decision key')
            spec = item['spec']
            if kind == 'CronJob':
                spec = spec['jobTemplate']['spec']
            container = next(c for c in spec['template']['spec']['containers'] if c['name'] == cases[key])
            rows[name] = dict(namespace=ns, kind=kind, workload=name, container=container['name'],
                              uid=meta['uid'], created=meta['creationTimestamp'], resources=container['resources'],
                              image=container['image'], replicas=spec.get('replicas', 1))
    if config['forecastSubject'] not in rows or len(rows) != sum(map(len, config['subjects'].values())):
        raise ValueError('Missing workload. Record the exclusion and create a new campaign')
    return [rows[key] for key in sorted(rows)]


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def observe(base, path, body=None):
    stamp = datetime.datetime.now(datetime.timezone.utc).isoformat()
    start = time.monotonic()
    raw = json.dumps(body).encode() if body is not None else None
    req = Request(base + '/api/v1/' + path, raw, {'Content-Type': 'application/json'})
    try:
        response = build_opener(NoRedirect(), ProxyHandler({})).open(req, timeout=65)
    except HTTPError as error:
        response = error
    with response:
        result = json.load(response)
    return dict(request=body, utc=stamp, duration_ms=1000*(time.monotonic()-start),
                http=response.status, result=result)


def capture(config, inventory, directory, revision):
    def verify():
        version = observe(config['api'], 'version')
        if version['http'] != 200 or version['result'].get('commit') != revision:
            raise ValueError('Wrong running candidate')

    verify()
    failures = []
    for mode in ('normal', 'high'):
        folder = directory / mode
        folder.mkdir()
        (folder / 'inventory.json').write_text(json.dumps(inventory, indent=2))
        for case in inventory:
            subject = {k: case[k] for k in ('namespace', 'kind', 'workload', 'container')}
            body = dict(subject, window='1h', dryRun=True)
            if mode == 'high':
                body['criticality'] = mode
            reply = observe(config['api'], 'recommendations:generate', body)
            (folder / (case['workload'] + '.json')).write_text(json.dumps(reply))
            if reply['http'] not in (200, 422) or (reply['http'] == 200 and not reply['result'].get('dryRun')):
                failures.append((mode, case['workload'], reply['http']))
    case = next(row for row in inventory if row['workload'] == config['forecastSubject'])
    subject = {k: case[k] for k in ('namespace', 'kind', 'workload', 'container')}
    results = {}
    for resource in ('cpu', 'memory'):
        for horizon, (steps, step) in HORIZONS.items():
            key = f'{resource}-{horizon}'
            result = observe(config['api'], 'forecasts', dict(subject, resource=resource, horizon=steps, step=step))
            results[key] = result
            rejected = result['http'] == 422 and result['result'].get('error', {}).get('code') != 'insufficient_history'
            evidence = result['result'].get('evidence', {})
            if (rejected or result['http'] not in (200, 422) or evidence.get('horizonSteps') != steps
                    or (result['http'] == 200 and len(result['result']['forecast']) != steps)):
                failures.append((key, result['http']))
    (directory / 'api-horizons.json').write_text(json.dumps(results))
    verify()
    if failures:
        raise ValueError(f'Unexpected API outcomes {failures}')

#!/usr/bin/env python3
"""Night-only cold snapshots; --check never stops/restarts any service."""
import argparse
import datetime as dt
import fcntl
import hashlib
import hmac
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from zoneinfo import ZoneInfo

REPO = Path(os.environ.get('NBASE_BACKUP_REPO', '/opt/nbase'))
ENV = REPO / 'deploy/docker/.env'
KEYS = Path(os.environ.get('NBASE_BACKUP_CREDENTIALS_FILE', '/etc/nbase/r2-backup.env'))
ROOT = Path('/var/lib/nbase/stacks')
LIMIT = 8 * 1024**3
UUID = re.compile(r'^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$')


def envfile(path):
    if path.stat().st_mode & 0o077:
        raise RuntimeError('credential file permissions must be 0600')
    return dict(line.split('=', 1) for line in path.read_text().splitlines()
                if line and not line.startswith('#') and '=' in line)


def command(args):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=360)
    if p.returncode:
        raise RuntimeError('Docker command failed; inspect service logs locally')
    return p.stdout


def api(config, project, method='GET', suffix='', data=None):
    req = urllib.request.Request('http://127.0.0.1:8080/console/v1/projects/' + project + '/supabase' + suffix,
        data=json.dumps(data).encode() if data is not None else None, method=method,
        headers={'X-API-Key': config['NBASE_API_KEY'], 'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=45) as response:
        return json.load(response)


def s3(config, query):
    now = dt.datetime.now(dt.timezone.utc)
    stamp, day = now.strftime('%Y%m%dT%H%M%SZ'), now.strftime('%Y%m%d')
    endpoint = urllib.parse.urlsplit(config.get('NBASE_BACKUP_S3_ENDPOINT', ''))
    bucket = config.get('NBASE_BACKUP_S3_BUCKET', '')
    if (endpoint.scheme != 'https' or not endpoint.hostname or endpoint.username or endpoint.password
            or endpoint.path not in ('', '/') or endpoint.query or endpoint.fragment):
        raise RuntimeError('an HTTPS R2 endpoint without credentials or path is required')
    if not re.fullmatch(r'[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]', bucket):
        raise RuntimeError('valid R2 bucket name required')
    host = endpoint.netloc
    path = '/' + bucket
    query = urllib.parse.urlencode(sorted(query.items()))
    digest = hashlib.sha256(b'').hexdigest()
    headers = 'host:' + host + '\nx-amz-content-sha256:' + digest + '\nx-amz-date:' + stamp + '\n'
    signed = 'host;x-amz-content-sha256;x-amz-date'
    canonical = 'GET\n' + path + '\n' + query + '\n' + headers + '\n' + signed + '\n' + digest
    scope = day + '/auto/s3/aws4_request'
    key = ('AWS4' + config['NBASE_BACKUP_S3_SECRET_KEY']).encode()
    for value in (day, 'auto', 's3', 'aws4_request'):
        key = hmac.new(key, value.encode(), hashlib.sha256).digest()
    signature = hmac.new(key, ('AWS4-HMAC-SHA256\n' + stamp + '\n' + scope + '\n' + hashlib.sha256(canonical.encode()).hexdigest()).encode(), hashlib.sha256).hexdigest()
    req = urllib.request.Request('https://' + host + path + '?' + query, headers={
        'X-Amz-Date': stamp, 'X-Amz-Content-Sha256': digest,
        'Authorization': 'AWS4-HMAC-SHA256 Credential=' + config['NBASE_BACKUP_S3_ACCESS_KEY'] + '/' + scope + ', SignedHeaders=' + signed + ', Signature=' + signature})
    with urllib.request.urlopen(req, timeout=45) as response:
        return ET.fromstring(response.read())


def remote_size(config):
    total, token = 0, None
    ns = {'s': 'http://s3.amazonaws.com/doc/2006-03-01/'}
    while True:
        query = {'list-type': '2', 'max-keys': '1000'}
        if token:
            query['continuation-token'] = token
        root = s3(config, query)
        total += sum(int(x.text) for x in root.findall('s:Contents/s:Size', ns))
        if root.findtext('s:IsTruncated', namespaces=ns) != 'true':
            return total
        token = root.findtext('s:NextContinuationToken', namespaces=ns)
        if not token:
            raise RuntimeError('invalid R2 pagination')


def in_window(now=None):
    return (now or dt.datetime.now(ZoneInfo('Europe/Istanbul'))).hour == 3


def projects():
    result = []
    for path in sorted(ROOT.glob('*/state.json')):
        project = path.parent.name
        if not UUID.fullmatch(project):
            continue
        state = json.loads(path.read_text())
        if state.get('operation_status') == 'running':
            raise RuntimeError('project operation active; maintenance deferred')
        if state.get('status') == 'ready':
            result.append(project)
    return result


def estimate(project):
    names = ['nbase-supa-' + project.replace('-', '') + '_' + suffix
             for suffix in ('db-data', 'storage-data', 'db-config', 'snippets')]
    volumes = json.loads(command(['docker', 'volume', 'inspect'] + names))
    total = 0
    for volume in volumes:
        if volume.get('Labels', {}).get('com.nbase.project') != project:
            raise RuntimeError('volume ownership mismatch')
        total += int(command(['du', '-sb', volume['Mountpoint']]).split()[0])
    return int(total * 1.3) + 32 * 1024**2


def main(check):
    config = envfile(ENV)
    config.update(envfile(KEYS))
    if not re.fullmatch('[0-9a-fA-F]{64}', config.get('NBASE_BACKUP_KEY', '')):
        raise RuntimeError('backup encryption key missing')
    ids = projects()
    if not ids:
        raise RuntimeError('no ready projects')
    expected = sum(estimate(p) for p in ids)
    used = remote_size(config)
    if used + expected > LIMIT:
        raise RuntimeError('R2 8 GiB safety budget exceeded; backup skipped')
    if shutil.disk_usage(ROOT).free < expected * 2 + 1024**3:
        raise RuntimeError('insufficient local backup space')
    for project in ids:
        state = api(config, project)
        if state.get('status') != 'ready' or state.get('operation_status') == 'running':
            raise RuntimeError('project not ready; backup skipped')
    print(json.dumps({'check': check, 'projects': len(ids), 'estimated_bytes': expected, 'remote_bytes': used}), flush=True)
    if check:
        return
    if not in_window():
        raise RuntimeError('backup starts permitted only 03:00–03:59 Europe/Istanbul')
    # Refresh rotated credentials and apply the prebuilt provisioner only at night.
    updates = {k: config[k] for k in (
        'NBASE_BACKUP_S3_ACCESS_KEY', 'NBASE_BACKUP_S3_SECRET_KEY', 'NBASE_BACKUP_S3_BUCKET')}
    updates['NBASE_BACKUP_S3_ENDPOINT'] = config['NBASE_BACKUP_S3_ENDPOINT'].rstrip('/')
    updates['NBASE_BACKUP_S3_REGION'] = 'auto'
    lines = [line for line in ENV.read_text().splitlines() if line.split('=', 1)[0] not in updates]
    temp = ENV.with_suffix('.nightly.tmp')
    with open(temp, 'x', opener=lambda p, flags: os.open(p, flags, 0o600)) as file:
        file.write('\n'.join(lines + [k + '=' + v for k, v in updates.items()]) + '\n')
    os.chown(temp, ENV.stat().st_uid, ENV.stat().st_gid)
    os.replace(temp, ENV)
    compose = ['docker', 'compose', '--env-file', str(ENV), '-p', 'docker', '-f', str(REPO / 'deploy/docker/compose.yaml'), '-f', str(REPO / 'deploy/docker/compose.cloudflare.yaml'), '--profile', 'unsafe-supabase-provisioner', '--profile', 'edge']
    command(compose + ['up', '-d', '--no-deps', '--no-build', '--wait', 'supabase-provisioner'])
    for project in ids:
        if not in_window():
            raise RuntimeError('maintenance window ended; remaining projects deferred')
        if api(config, project).get('status') != 'ready':
            raise RuntimeError('project no longer ready')
        operation = api(config, project, 'POST', '/backups', {})['operation_id']
        deadline = time.monotonic() + 36 * 60
        while time.monotonic() < deadline:
            time.sleep(5)
            state = api(config, project)
            if state.get('operation_id') != operation:
                raise RuntimeError('unexpected operation replaced backup')
            if state.get('operation_status') == 'running':
                continue
            if state.get('operation_status') != 'succeeded' or state.get('status') != 'ready':
                raise RuntimeError('backup or project recovery failed; remaining projects deferred')
            backup = state.get('operation_result', {}).get('backup_id', '')
            if not UUID.fullmatch(backup):
                raise RuntimeError('backup result missing')
            receipt = ROOT / project / 'backups' / backup / 'remote.json'
            if not receipt.exists() or not json.loads(receipt.read_text()).get('replicated'):
                raise RuntimeError('remote replication receipt missing')
            print(json.dumps({'project': project, 'backup': backup, 'status': 'replicated-and-ready'}), flush=True)
            break
        else:
            raise RuntimeError('backup timeout; inspect project before next attempt')
    print('Nightly backup completed', flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--check', action='store_true')
    args = parser.parse_args()
    os.umask(0o077)
    try:
        with open('/run/lock/nbase-nightly-backup.lock', 'a') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            main(args.check)
    except Exception as error:
        # HTTP errors and subprocess output may contain credentials; log types only.
        print('Nightly backup failed: ' + (str(error) if type(error) is RuntimeError else type(error).__name__), file=sys.stderr)
        sys.exit(1)

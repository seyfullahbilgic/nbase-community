#!/usr/bin/env python3
"""Read-only, secret-free single-host deployment diagnostics (Python stdlib)."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess

ROOT = Path(__file__).resolve().parent
GIB = 1024 ** 3


def run(args, cwd):
    try:
        return subprocess.run(args, cwd=cwd, capture_output=True, text=True, timeout=30)
    except (OSError, subprocess.TimeoutExpired):
        return None


def settings(path):
    # Read only non-secret routing/path switches; never source .env as shell code.
    allowed = {'NBASE_STACK_STATE_ROOT', 'NBASE_RELEASES_ROOT', 'NBASE_EDGE_ENABLED',
               'NBASE_SUPABASE_STACKS', 'NBASE_IP_ACCESS', 'NBASE_PUBLIC_ORIGIN', 'NBASE_PLATFORM_SIGNUP',
               'NBASE_TUNNEL_TOKEN_FILE'}
    result = {}
    for line in path.read_text().splitlines():
        key, sep, value = line.partition('=')
        if sep and key.strip() in allowed:
            result[key.strip()] = value.strip().strip("'\"")
    return result


def inspect(root=ROOT, preflight=False):
    checks = []

    def add(name, status, message):
        checks.append({'check': name, 'status': status, 'message': message})

    env = root / '.env'
    cfg = {}
    try:
        mode = env.lstat().st_mode
        if not stat.S_ISREG(mode) or stat.S_IMODE(mode) & 0o077:
            add('secret_permissions', 'fail', '.env normal dosya ve izinleri 0600 olmalı.')
        else:
            cfg = settings(env)
            add('secret_permissions', 'ok', '.env grup/diğer kullanıcı erişimine kapalı.')
    except (OSError, UnicodeError):
        add('secret_permissions', 'fail', '.env okunamıyor; önce kurulum betiğini çalıştırın.')
    for key, default in [('NBASE_STACK_STATE_ROOT', '/var/lib/nbase/stacks'),
                         ('NBASE_RELEASES_ROOT', '/var/lib/nbase/releases')]:
        path = Path(cfg.get(key) or default)
        try:
            safe = path.is_absolute() and not any(p.is_symlink() for p in [path, *path.parents])
            safe = safe and path.is_dir() and stat.S_IMODE(path.stat().st_mode) == 0o700
            add(key.lower(), 'ok' if safe else 'fail',
                'Dizin izinleri uygun.' if safe else 'Mutlak, symlink içermeyen 0700 dizin gerekli.')
        except OSError:
            add(key.lower(), 'fail', 'Dizin erişilemiyor; kurulum ve izinleri kontrol edin.')
    try:
        free = shutil.disk_usage(root).free / GIB
        add('checkout_disk', 'ok' if free >= 40 else 'warn', f'Checkout diskinde {free:.1f} GiB boş; ilk proje için en az 40 GiB önerilir.')
    except OSError:
        add('checkout_disk', 'warn', 'Boş disk ölçülemedi.')
    try:
        total = os.sysconf('SC_PHYS_PAGES') * os.sysconf('SC_PAGE_SIZE') / GIB
        add('memory', 'ok' if total >= 12 else 'warn', f'Host RAM {total:.1f} GiB; tek proje ve kontrol düzlemi için 12–16 GiB önerilir.')
    except (ValueError, OSError):
        add('memory', 'warn', 'Host RAM ölçülemedi.')
    if cfg.get('NBASE_PLATFORM_SIGNUP') == 'enabled':
        add('signup', 'warn', 'Açık platform kaydı etkin; kişisel kullanımda disabled önerilir.')
    if not cfg.get('NBASE_PUBLIC_ORIGIN', '').startswith('https://'):
        add('https', 'warn', 'HTTPS public origin ayarını kontrol edin.')
    version = run(['docker', 'compose', 'version', '--short'], root)
    match = re.search(r'(\d+)\.(\d+)', version.stdout) if version and version.returncode == 0 else None
    good = bool(match and tuple(map(int, match.groups())) >= (2, 24))
    add('compose', 'ok' if good else 'fail', 'Compose sürümü uygun.' if good else 'Docker Compose v2.24+ kurulu ve erişilebilir olmalı.')
    daemon = run(['docker', 'info', '--format', '{{json .DockerRootDir}}'], root)
    if not daemon or daemon.returncode != 0:
        add('docker', 'fail', 'Docker daemon erişilemiyor; servisi ve kullanıcı yetkisini kontrol edin.')
        return checks
    add('docker', 'ok', 'Docker daemon erişilebilir.')
    try:
        docker_root = Path(json.loads(daemon.stdout))
        free = shutil.disk_usage(docker_root).free / GIB
        add('docker_disk', 'ok' if free >= 40 else 'warn', f'Docker diskinde {free:.1f} GiB boş; imaj/veri/yedekler için pay bırakın.')
        state_root = Path(cfg.get('NBASE_STACK_STATE_ROOT') or '/var/lib/nbase/stacks')
        free = shutil.disk_usage(state_root).free / GIB
        add('state_disk', 'ok' if free >= 40 else 'warn', f'Proje state/yedek diskinde {free:.1f} GiB boş.')
    except (OSError, ValueError, TypeError):
        add('data_disks', 'warn', 'Docker/state diskleri ölçülemedi; host üzerinde ayrıca kontrol edin.')
    compose = ['docker', 'compose', '--profile', 'edge', '--profile', 'unsafe-supabase-provisioner']
    if cfg.get('NBASE_TUNNEL_TOKEN_FILE'):
        compose += ['-f', 'compose.yaml', '-f', 'compose.cloudflare.yaml']
        add('cloudflare_tunnel', 'ok', 'Cloudflare Tunnel modu: origin portları yalnızca Docker iç ağında.')
    elif cfg.get('NBASE_IP_ACCESS') == 'enabled':
        compose += ['-f', 'compose.yaml', '-f', 'compose.ip.yaml']
        add('ip_http', 'warn', 'Geçici IP/HTTP modu: Dashboard 80, Studio 8081, proje API 8082. Trafik şifrelenmez.')
    validated = run(compose + ['config', '--quiet'], root)
    valid = validated is not None and validated.returncode == 0
    # Never echo stdout/stderr from config/inspect: these can contain interpolated credentials.
    add('configuration', 'ok' if valid else 'fail', 'Compose yapılandırması geçerli.' if valid else 'Compose yapılandırması geçersiz; .env alanlarını yerelde kontrol edin.')
    if preflight or not valid:
        return checks
    result = run(compose + ['ps', '--all', '--format', 'json'], root)
    try:
        if not result or result.returncode != 0:
            raise ValueError()
        raw = result.stdout.strip()
        rows = json.loads(raw) if raw.startswith('[') else [json.loads(line) for line in raw.splitlines()]
        by_service = {row['Service']: row for row in rows}
        expected = ['api', 'postgres', 'project-postgres']
        if cfg.get('NBASE_SUPABASE_STACKS') == 'enabled':
            expected.append('supabase-provisioner')
        if cfg.get('NBASE_EDGE_ENABLED') == 'enabled' or cfg.get('NBASE_IP_ACCESS') == 'enabled':
            expected.append('edge')
        if cfg.get('NBASE_TUNNEL_TOKEN_FILE'):
            expected.append('cloudflared')
        for service in expected:
            row = by_service.get(service, {})
            state, health = row.get('State'), row.get('Health')
            status = 'ok' if state == 'running' and health in ('', None, 'healthy') else 'warn' if state == 'running' and health == 'starting' else 'fail'
            add('service_' + service, status, 'Çalışıyor.' if status == 'ok' else 'Henüz hazır değil; ilgili servisin loglarını yerelde inceleyin.')
    except (ValueError, KeyError, TypeError):
        add('services', 'fail', 'Compose servis durumu okunamadı.')
    add('scope', 'warn', 'Bu kontrol proje servislerini, TLS/DNS ve yedek kurtarılabilirliğini doğrulamaz; Dashboard ve restore provasıyla kontrol edin.')
    return checks


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--json', action='store_true', help='Machine-readable, secret-free results')
    parser.add_argument('--preflight', action='store_true', help='Do not require running services')
    args = parser.parse_args()
    checks = inspect(preflight=args.preflight)
    if args.json:
        print(json.dumps({'checks': checks, 'ok': not any(c['status'] == 'fail' for c in checks)}, ensure_ascii=False))
    else:
        for check in checks:
            print(f"[{check['status'].upper()}] {check['check']}: {check['message']}")
    return int(any(c['status'] == 'fail' for c in checks))


if __name__ == '__main__':
    raise SystemExit(main())

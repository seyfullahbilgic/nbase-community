#!/usr/bin/env bash
# Explicit deployment command: preserves existing credentials and persistent volumes.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
[[ $# == 2 ]] || { echo 'Usage: bash install-ubuntu.sh DOMAIN EMAIL | --ip SERVER_IP' >&2; exit 2; }
command -v docker >/dev/null
command -v python3 >/dev/null
docker compose version >/dev/null
python3 - "$1" "$2" <<'PY'
import os,sys,secrets,re,pathlib,ipaddress
host,email=sys.argv[1:]
ip_mode=host=='--ip'
if ip_mode:
 host=str(ipaddress.ip_address(email));email=''
if not ip_mode and (not re.fullmatch(r'(?=.{1,253}$)[a-z0-9]+(?:[.-][a-z0-9-]+)+',host) or not re.fullmatch(r'[^\s@]+@[^\s@]+\.[^\s@]+',email)):
 raise SystemExit('Valid DNS hostname and ACME email required')
p=pathlib.Path('.env')
ip_values={'NBASE_PLATFORM_DOMAIN':host,'NBASE_PUBLIC_ORIGIN':'http://'+('['+host+']' if ':' in host else host),'NBASE_INSECURE_HTTP':'enabled','NBASE_IP_ACCESS':'enabled','NBASE_EDGE_ENABLED':'disabled','NBASE_PROJECT_DOMAIN_SUFFIX':''} if ip_mode else {}

if p.is_symlink(): raise SystemExit('Refusing symlink .env')
if p.exists():
 os.chmod(p,0o600)
 if ip_mode:
  lines=p.read_text().splitlines();seen=set();out=[]
  for line in lines:
   key=line.split('=',1)[0].strip()
   if key in ip_values:out.append(key+'='+ip_values[key]);seen.add(key)
   else:out.append(line)
  out.extend(key+'='+value for key,value in ip_values.items() if key not in seen)
  p.write_text('\n'.join(out)+'\n')
 print('Existing credentials preserved; IP routing switches updated.' if ip_mode else 'Existing .env preserved; review domain and feature configuration before continuing.')
else:
 values={'COMPOSE_PROJECT_NAME':'nbase','NBASE_PLATFORM_DOMAIN':host,'NBASE_PUBLIC_ORIGIN':'https://'+host,'NBASE_ACME_EMAIL':email,'NBASE_PLATFORM_ENABLED':'enabled','NBASE_SUPABASE_STACKS':'enabled','NBASE_CORE_BACKEND':'enabled','NBASE_EDGE_ENABLED':'enabled','NBASE_PLATFORM_SIGNUP':'disabled','NBASE_ENABLE_RESTORE':'disabled','NBASE_ALLOW_PROJECT_EGRESS':'disabled','NBASE_STACK_STATE_ROOT':'/var/lib/nbase/stacks','NBASE_RELEASES_ROOT':'/var/lib/nbase/releases'}
 values.update(ip_values)
 for key in ['POSTGRES_PASSWORD','PROJECT_POSTGRES_PASSWORD','NBASE_API_KEY','NBASE_CORE_KEY','NBASE_PROVISIONER_TOKEN','NBASE_BACKUP_KEY','WORKER_TOKEN']:values[key]=secrets.token_hex(32)
 with os.fdopen(os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as f:
  for k,v in values.items():f.write(k+'='+v+'\n')
 print('Created .env with independent random credentials; values are not printed.')
PY
# Do not let Docker create the secret-bearing state directory with mode 0755.
python3 - <<'PYROOT'
import os,pathlib,stat
values={}
for line in pathlib.Path('.env').read_text().splitlines():
 if '=' in line and not line.lstrip().startswith('#'):
  k,v=line.split('=',1);values[k.strip()]=v.strip().strip("'\"")
for key,default in [('NBASE_STACK_STATE_ROOT','/var/lib/nbase/stacks'),('NBASE_RELEASES_ROOT','/var/lib/nbase/releases')]:
 p=pathlib.Path(values.get(key) or default)
 if not p.is_absolute() or any(x.is_symlink() for x in [p,*p.parents]):raise SystemExit('Unsafe bind directory')
 try:p.mkdir(mode=0o700,parents=True,exist_ok=True)
 except PermissionError:raise SystemExit('Create state/release roots with sudo install -d -m 0700, then rerun')
 if stat.S_IMODE(p.stat().st_mode)!=0o700:raise SystemExit('State/release roots must have mode 0700; review existing directory permissions')
PYROOT
bash ./doctor.sh --preflight
compose_files=(-f compose.yaml)
if [[ "$1" == --ip ]]; then compose_files+=(-f compose.ip.yaml); fi
docker compose "${compose_files[@]}" --profile edge --profile unsafe-supabase-provisioner up --build -d
for attempt in {1..60}; do
 if curl --fail --silent http://127.0.0.1:8080/readyz >/dev/null; then
  echo 'API ready. Open your configured HTTPS domain and complete initial administrator setup.'
  echo 'Keep .env and the independent backup key offline; neither is stored in Git.'
  echo 'Diagnostics: sudo bash deploy/docker/doctor.sh (from repository root).'
  exit 0
 fi
 sleep 2
done
echo 'API readiness timed out. Inspect: docker compose logs --tail=100 api postgres' >&2
exit 1

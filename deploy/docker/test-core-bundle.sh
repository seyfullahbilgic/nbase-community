#!/usr/bin/env bash
# Unit checks by default; --integration adds isolated real-PostgreSQL tests.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
mode="${1:---unit}"
[[ "$mode" == --unit || "$mode" == --integration || "$mode" == --ubuntu ]] || { echo 'Usage: test-core-bundle.sh [--unit|--integration|--ubuntu]' >&2; exit 2; }
command -v go >/dev/null || { echo 'Go 1.27.5 is required' >&2; exit 1; }
work="$(mktemp -d)"
container="nbase-core-test-${RANDOM}-$$"
stack="nbase-core-e2e-$$"
lab="nbase-core-relay-$$"
unset NBASE_TEST_API_IMAGE
compose(){ docker --host=unix:///var/run/docker.sock compose --env-file "$work/test.env" -p "$stack" -f "$ROOT/deploy/docker/compose.yaml" -f "$work/override.yaml" "$@"; }
socket_compose(){ docker --host=unix:///var/run/docker.sock compose --env-file "$work/test.env" -p "$lab" -f "$ROOT/deploy/docker/compose.core-relay.yaml" -f "$work/socket-override.yaml" "$@"; }
cleanup() {
 if [[ "$mode" == --ubuntu ]]; then
  socket_compose down -v --remove-orphans >/dev/null 2>&1 || true
  compose down -v --remove-orphans >/dev/null 2>&1 || true
  if [[ -n "${NBASE_TEST_API_IMAGE:-}" ]]; then
   docker --host=unix:///var/run/docker.sock image rm "$NBASE_TEST_API_IMAGE" >/dev/null 2>&1 || true
  fi
 fi
 if [[ "$mode" != --unit ]]; then
  docker --host=unix:///var/run/docker.sock rm -fv "$container" >/dev/null 2>&1 || true
 fi
 rm -rf "$work"
}
trap cleanup EXIT
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/docker -p 'test_*.py'
unset NBASE_TEST_DATABASE_URL
for app in api gateway relay worker provisioner cli; do
 (cd "apps/$app"; go build -mod=readonly -o "$work/$app" .; go test -mod=readonly -race ./...; go vet -mod=readonly ./...)
done
if command -v node >/dev/null; then node --check apps/api/web/core.js; node --check apps/api/web/supabase.js; node --check apps/api/web/app.js; node --check apps/api/web/cloud.js; node --check apps/api/web/workspace.js; node --check apps/api/web/studio-shell.js; node --check apps/api/web/settings-ui.js; node --check apps/api/web/workspace-router.js; node --check apps/api/web/studio-embed.js; node tests/studio-menu-contract.mjs; node tests/studio-theme-bridge.mjs; node --check apps/api/web/studio-boot.js; node tests/dashboard-secrets.mjs; node tests/cloud-dashboard.mjs; node tests/studio-navigation.mjs; node tests/jose-offline.mjs; fi
# Validate compose with transient, generated local test credentials, never print them.
python3 - "$work/test.env" <<'PY'
import sys,secrets,os
fd=os.open(sys.argv[1],os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
with os.fdopen(fd,'w') as f:
 for k in ['POSTGRES_PASSWORD','PROJECT_POSTGRES_PASSWORD','NBASE_API_KEY','WORKER_TOKEN','NBASE_CORE_KEY','NBASE_RELAY_TOKEN']:
  f.write(k+'='+secrets.token_hex(32)+'\n')
PY
docker --host=unix:///var/run/docker.sock compose --env-file "$work/test.env" -f deploy/docker/compose.yaml config --quiet
docker --host=unix:///var/run/docker.sock compose --env-file "$work/test.env" -f deploy/docker/compose.yaml -f deploy/docker/compose.ip.yaml config --quiet
if [[ "$mode" != --unit ]]; then
 export POSTGRES_PASSWORD
 POSTGRES_PASSWORD="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
 docker --host=unix:///var/run/docker.sock run -d --name "$container" -e POSTGRES_PASSWORD -e POSTGRES_USER=nbase_test -e POSTGRES_DB=nbase_test -p 127.0.0.1::5432 postgres:17-alpine >/dev/null
 ready=false
 for attempt in {1..60}; do
  if docker --host=unix:///var/run/docker.sock exec "$container" pg_isready -h 127.0.0.1 -U nbase_test -d nbase_test >/dev/null 2>&1; then ready=true; break; fi
  sleep 1
 done
 [[ "$ready" == true ]] || { echo 'Disposable PostgreSQL did not become ready' >&2; exit 1; }
 address="$(docker --host=unix:///var/run/docker.sock port "$container" 5432/tcp)"
 export NBASE_TEST_DATABASE_URL="postgres://nbase_test:${POSTGRES_PASSWORD}@${address}/nbase_test?sslmode=disable"
 (cd apps/api; go test -mod=readonly -race -count=1 -run 'Test(Core|CloudPlatform)Integration' -v ./...)
fi

if [[ "$mode" == --ubuntu ]]; then
 # This test creates and removes only uniquely named, disposable stacks.
 set -a
 source "$work/test.env"
 set +a
 cat > "$work/override.yaml" <<'YAML'
services:
  api:
    image: ${NBASE_TEST_API_IMAGE:?Set the disposable test image tag}
    ports: !override ["127.0.0.1::8080"]
    environment:
      NBASE_CORE_BACKEND: enabled
      NBASE_ENABLE_UNSAFE_SQL: enabled
YAML
 cat > "$work/socket-override.yaml" <<'YAML'
services:
  relay:
    ports: !override ["127.0.0.1::8091"]
YAML
 export NBASE_TEST_API_IMAGE="${stack}:local"
 build_args=()
 if [[ -f /etc/ssl/certs/ca-certificates.crt ]]; then build_args+=(--secret id=proxy_ca,src=/etc/ssl/certs/ca-certificates.crt); fi
 docker --host=unix:///var/run/docker.sock build "${build_args[@]}" -t "$NBASE_TEST_API_IMAGE" apps/api
 compose up -d --wait
 api_health="$(docker --host=unix:///var/run/docker.sock inspect --format '{{.State.Health.Status}}' "$(compose ps -q api)")"
 [[ "$api_health" == healthy ]] || { echo 'Compose API healthcheck did not report healthy' >&2; exit 1; }
 export NBASE_TEST_PROJECT_FILE="$work/project-id"
 export NBASE_TEST_HTTP_BASE="http://$(compose port api 8080)"
 python3 - <<'PYHTTP'
import os,json,urllib.request,urllib.error,time
base=os.environ['NBASE_TEST_HTTP_BASE']
def call(method,path,data=None,token=None,admin=True,want=200):
 body=None if data is None else json.dumps(data).encode()
 headers={'Content-Type':'application/json'}
 if admin:headers['X-API-Key']=os.environ['NBASE_API_KEY']
 if token:headers['Authorization']='Bearer '+token
 req=urllib.request.Request(base+path,data=body,method=method,headers=headers)
 try:
  with urllib.request.urlopen(req,timeout=20) as r:
   assert r.status==want
   return json.load(r)
 except urllib.error.HTTPError as e:
  assert e.code==want, f'{method} {path}: HTTP {e.code}, expected {want}'
for _ in range(40):
 try:call('GET','/readyz');break
 except (OSError,AssertionError):time.sleep(.5)
else:raise RuntimeError('Compose API not ready')
assert call('GET','/healthz',admin=False)['status']=='ok'
with urllib.request.urlopen(base+'/',timeout=10) as dashboard:
 assert dashboard.headers.get_content_type()=='text/html'
 assert b'nBase' in dashboard.read()
org=call('POST','/v1/organizations',{'name':'compose-smoke'},want=201)['id']
p=call('POST','/v1/projects',{'organization_id':org,'name':'compose-project','runtime':'docker'},want=201)['id']
with open(os.environ['NBASE_TEST_PROJECT_FILE'],'w') as f:f.write(p)
path='/v1/projects/'+p
call('POST',path+'/provision')
call('POST',path+'/database/initialize')
call('POST',path+'/database/tables/notes',{'columns':[{'name':'title','type':'text'}]})
call('POST',path+'/auth/users',{'email':'smoke@example.test','password':'smoke-test-password-123'},want=201)
pair=call('POST',path+'/auth/token',{'email':'smoke@example.test','password':'smoke-test-password-123'},admin=False)
token=pair['access_token']
call('POST',path+'/rest/v1/notes',{'title':'Compose smoke'},token,False)
assert len(call('GET',path+'/rest/v1/notes',token=token,admin=False)['rows'])==1
call('GET',path+'/rest/v1/notes',admin=True,want=401)
assert call('GET',path+'/proxy/metrics')['project_id']==p
call('GET',path+'/proxy/metrics',admin=False,want=401)
print('Compose HTTP smoke: provision, auth, RLS Data API passed')
PYHTTP
 export PROJECT_SUFFIX="$(tr -d '-' < "$work/project-id")"
 export NBASE_CONTROL_NETWORK="${stack}_default"
 socket_compose up --build -d --wait
 export NBASE_TEST_RELAY_BASE="http://$(socket_compose port relay 8091)"
 python3 - <<'PYRELAY'
import os,urllib.request,urllib.error,time
base=os.environ['NBASE_TEST_RELAY_BASE']
def get(path,token,expected):
 headers={} if token is None else {'X-Nbase-Relay-Token':token}
 try:
  with urllib.request.urlopen(urllib.request.Request(base+path,headers=headers),timeout=5) as r:
   assert r.status==expected
   assert r.read()==b'nBase demo application ready\n'
   assert r.headers['X-Nbase-Route']=='project-socket-relay'
 except urllib.error.HTTPError as e:assert e.code==expected,f'relay HTTP {e.code} expected {expected}'
for _ in range(40):
 try:get('/',os.environ['NBASE_RELAY_TOKEN'],200);break
 except (OSError,AssertionError):time.sleep(.5)
else:raise RuntimeError('Socket relay not ready')
get('/',None,401);get('/','invalid',401);get('/other',os.environ['NBASE_RELAY_TOKEN'],404)
# Verify the live API talks to this project's fixed relay alias on the control network.
p=open(os.environ['NBASE_TEST_PROJECT_FILE']).read()
api=os.environ['NBASE_TEST_HTTP_BASE']
def api_request(method,path,data=None,expected=200):
 import json
 headers={'X-API-Key':os.environ['NBASE_API_KEY'],'Content-Type':'application/json'}
 body=None if data is None else json.dumps(data).encode()
 try:
  with urllib.request.urlopen(urllib.request.Request(api+path,data=body,method=method,headers=headers),timeout=10) as r:
   assert r.status==expected
   return r.read()
 except urllib.error.HTTPError as e:assert e.code==expected,f'API relay HTTP {e.code} expected {expected}'
api_request('PUT','/v1/projects/'+p+'/relay',{'token':os.environ['NBASE_RELAY_TOKEN']})
assert api_request('GET','/apps/'+p+'/')==b'nBase demo application ready\n'
api_request('PUT','/v1/projects/'+p+'/relay',{'token':'wrong-but-long-enough-relay-token-12345'})
api_request('GET','/apps/'+p+'/',expected=502)
api_request('DELETE','/v1/projects/'+p+'/relay')
print('Live API/Gateway/Unix-socket/Relay: success, unauthorized, invalid path and fail-closed checks passed')
PYRELAY
 compose restart api
 export NBASE_TEST_HTTP_BASE="http://$(compose port api 8080)"
 python3 - <<'PYRESTART'
import json,os,time,urllib.request
base=os.environ['NBASE_TEST_HTTP_BASE']
for _ in range(40):
 try:
  with urllib.request.urlopen(base+'/readyz',timeout=3) as response:
   assert json.load(response)['status']=='ready'
  break
 except OSError:
  time.sleep(.5)
else:
 raise RuntimeError('API did not become ready after restart')
PYRESTART
 socket_compose down -v --remove-orphans
 compose down -v --remove-orphans
 docker --host=unix:///var/run/docker.sock image rm "$NBASE_TEST_API_IMAGE" >/dev/null
fi
echo "PASS: Core Backend $mode checks"

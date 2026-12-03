# Phase 10 — Docker test container lifecycle (experimental)

The opt-in Docker worker supports `POST /v1/containers/{uuid}/create`, `POST /v1/containers/{uuid}/start`, `POST /v1/containers/{uuid}/stop` and `GET /v1/containers/{uuid}/status`. All require the `X-Worker-Token` header. No host ports are published and the nBase API is not yet connected to these endpoints.

**Safety:** Docker socket access is effectively host-root privilege. Only use on a dedicated disposable test host. This prototype does not provide hardened multi-tenant isolation. Existing containers are never deleted or renamed. A container can only be operated on if its expected name and ownership labels match.

The worker permits only `busybox:1.36` with the fixed `sleep 3600` command. It uses a previously created internal project network, a read-only root filesystem, dropped Linux capabilities, no-new-privileges, memory/CPU/PID limits, and no host mounts or ports.

## Smoke test

On the dedicated test host, with the worker enabled:

```bash
cd ~/nBase/deploy/docker
docker pull busybox:1.36
docker compose --profile unsafe-docker-worker up -d --build
export WORKER_TOKEN="$(sed -n 's/^WORKER_TOKEN=//p' .env | tail -n 1 | tr -d '\r')"
```

Run inside the worker container (token is not echoed):

```bash
ID=a80f5a68-8ac1-44fd-8dc1-10dd3e1b8c2b
for ACTION in create start; do
  docker compose exec -T -e WORKER_TOKEN="$WORKER_TOKEN" docker-worker sh -c \
    'wget -qO- --post-data="" --header="X-Worker-Token: $WORKER_TOKEN" "http://127.0.0.1:8090/v1/containers/'"$ID"'/'"$ACTION"'"'
done
docker compose exec -T -e WORKER_TOKEN="$WORKER_TOKEN" docker-worker sh -c \
  'wget -qO- --header="X-Worker-Token: $WORKER_TOKEN" "http://127.0.0.1:8090/v1/containers/'"$ID"'/status"'
docker ps --filter label=com.nbase.kind=test
```

Use the same pattern with `stop` to stop the container, then verify its status. A stopped test container remains on disk intentionally. No delete endpoint exists in this phase.

**Caveats:** If `busybox:1.36` is not pulled locally, create returns an error. A container can stop naturally after one hour because of the fixed sleep duration. The worker has no audit log, rate limiting, RBAC, or scheduling/reconciliation; do not deploy to production.

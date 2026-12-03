# Phase 11 — Dashboard test container controls

The nBase API proxies project-scoped requests to the opt-in Docker worker. Only ready Docker projects can use these endpoints:

- `POST /v1/projects/{id}/runtime/create`
- `POST /v1/projects/{id}/runtime/start`
- `POST /v1/projects/{id}/runtime/stop`
- `GET /v1/projects/{id}/runtime/status`

All requests require `X-API-Key`. The worker token is kept server-side, not sent to the browser. The API uses the fixed Docker Compose service URL `http://docker-worker:8090` and a bounded response size.

## Test-host setup

```bash
cd ~/nBase/deploy/docker
docker pull busybox:1.36
docker compose --profile unsafe-docker-worker up -d --build
docker compose --profile unsafe-docker-worker ps
curl http://localhost:8080/readyz
```

Open the Dashboard and select a ready Docker project. The buttons CREATE / START / STOP / STATUS control the fixed BusyBox test container, not the database or application services. Existing Phase 10 test containers are retained: use START rather than CREATE for a previously created container.

## Security caveats

This is **test-only**. Docker socket mounting is effectively host-root-equivalent. The worker and API share a Docker Compose network and rely on a shared token, not mutual TLS or network policy. The API uses one administrator API key, with no per-user RBAC or audit trail. Never expose this setup on an untrusted network or run it on a shared/production host.

Future work: isolated worker host, scoped broker, job queue, RBAC, audit logging, per-project limits, reconciliation, Kubernetes runtime support.

# Phase 9 — Opt-in Docker network worker (experimental)

This phase introduces an isolated worker service with a narrow HTTP API for creating **internal, project-specific Docker networks**. It does **not** create containers, deploy apps, or attach databases to networks. No existing project is modified.

## Important security boundary

Mounting `/var/run/docker.sock` into any container gives effectively **root-equivalent control over the Docker host**, even when the process inside runs as an unprivileged user. The worker is **disabled by default** and is **not** exposed on host ports. Its HTTP interface requires a separate 32+ character WORKER_TOKEN. This token is not the public API key.

The worker is not yet wired to the nBase API. To try it, run it only on a dedicated disposable test host and enable the explicit Docker Compose profile. Do not enable this on a production or shared Docker host. Future work should replace raw Docker socket access with a restricted broker or a separate provisioner host.

## Local smoke test (dedicated host only)

1. Set `WORKER_TOKEN` (at least 32 characters) in `deploy/docker/.env`.
2. Enable the opt-in worker profile: `docker compose --profile unsafe-docker-worker up -d --build`.
3. Verify `docker compose ps` shows the worker. No host port is published.
4. Worker endpoint `POST /v1/networks/{uuid}` requires `X-Worker-Token`; only canonical lowercase UUIDs are accepted.
5. Inspect networks with `docker network ls --filter label=com.nbase.managed=true`.

Do not mount the Docker socket into the API. This phase deliberately does not add an API endpoint that can remotely invoke the worker.

The network uses `Internal: true` and carries `com.nbase.managed` and `com.nbase.project` labels. This is a functional prototype, not a hardened multi-tenant isolation guarantee.

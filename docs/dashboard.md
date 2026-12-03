# nBase Dashboard — Phase 3 preview

The dashboard is served by the Go API at `/`. It supports organization and project CRUD creation/listing with the existing control-plane API. This is **not Supabase Studio**; Studio integration remains planned.

## Run

```bash
cd deploy/docker
docker compose up -d --build
curl http://localhost:8080/readyz
```

Open `http://localhost:8080/` **on the Ubuntu host**. Docker Compose binds the API to `127.0.0.1` intentionally. To access it from your workstation, use an SSH tunnel: `ssh -L 8080:127.0.0.1:8080 nadmin@YOUR_UBUNTU_HOST`, then open `http://localhost:8080/` locally.

Enter the existing `NBASE_API_KEY` from your Ubuntu `.env` file. It is held only in browser tab memory (not localStorage or cookies). Do not expose this preview UI to the internet: the shared administrator API key is a temporary development mechanism. Before production, implement per-user login, scoped RBAC, sessions, CSRF protection and TLS.

## Scope
- Organizations: list/create.
- Projects: list/create, runtime Docker or Kubernetes.
- Project status is `pending`; provisioning is **not** implemented.
- Docker and Kubernetes deploy the same Go API, so the UI works with both. Helm deployments still require an external PostgreSQL instance and the Kubernetes Secret configured in Phase 2.

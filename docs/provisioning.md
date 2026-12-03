# Phase 5 — Docker project database provisioning (preview)

This is a **deliberately limited** first provisioning step: manually trigger an API call to create one PostgreSQL **database** per project inside a separate PostgreSQL 17 instance. It does **not** create Docker containers, per-project database users, credentials, or Supabase services. It does not require mounting the Docker socket.

## Setup
The Compose stack includes a separate `project-postgres` service with its own persistent volume. Add `PROJECT_POSTGRES_PASSWORD` (generate with `openssl rand -hex 32`) to the existing `.env` file.

## Provision
Create a new project with runtime `docker` in the dashboard. Use its UUID:

```bash
curl -X POST "http://localhost:8080/v1/projects/PROJECT_UUID/provision" \
  -H "X-API-Key: $NBASE_API_KEY"
```

Successful response includes `status: ready` and a database name such as `nbase_p_<uuid-without-dashes>`.

Check the separate project PostgreSQL instance:

```bash
docker compose exec project-postgres psql -U nbase_provisioner -d postgres -c '\\l'
```

## Safety and limitations
- The existing `postgres` service and its `pgdata` volume remain untouched.
- The separate provisioning PostgreSQL superuser password is available only to the API service in this **local development** setup. Do not expose the API publicly.
- Concurrent requests to the same project are rejected via a conditional status update.
- A partial failure may leave a database created while the project is marked failed. Do not delete project databases automatically.
- No project database credentials are issued; future versions must add least-privilege roles, encrypted secret storage, retries, audit logs, reconciliation and a separate provisioning worker.
- Back up data before upgrading. **Do not use `docker compose down -v`**, which deletes volumes.

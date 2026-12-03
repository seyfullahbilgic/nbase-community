# Phase 6 — Per-project PostgreSQL credentials (preview)

For **new** Docker projects, `POST /v1/projects/{id}/provision` creates:
- A database named `nbase_p_<uuid>`
- A separate LOGIN role named `nbase_u_<uuid>` with a cryptographically generated 64-character hex password
- Ownership of the project database assigned to that role
- CONNECT privilege revoked from PUBLIC on that database

The password is returned **once**, in the JSON response, and is **not persisted** in nBase. Save it immediately in a secure secrets manager. Never paste the full response into tickets, chats, logs or screenshots. Avoid using `curl -v` or shell tracing (`set -x`).

The existing Phase 5 project `nbase-test` is intentionally unchanged: its database remains owned by `nbase_provisioner`. This release does not migrate previously provisioned databases or expose their passwords.

## Local smoke test

1. Back up the control-plane PostgreSQL database and retain existing Docker volumes.
2. Update to the Phase 6 branch and rebuild.
3. Create a **new** Docker project through the dashboard.
4. Provision the new project using the API. Save the returned `database_user` and `database_password` securely.
5. Confirm the new role is not a superuser and does not have CREATEDB/CREATEROLE:

```sh
docker compose exec project-postgres psql -U nbase_provisioner -d postgres \
  -c "SELECT rolname,rolsuper,rolcreatedb,rolcreaterole FROM pg_roles WHERE rolname LIKE 'nbase_u_%';"
```

6. Confirm the role can connect to its own database using `psql` and its password. Verify it cannot connect to other project databases.

## Security boundaries

- The project PostgreSQL instance remains shared between project databases; this is **logical isolation**, not container/network isolation.
- API key authentication is temporary. Do not expose the admin API or dashboard publicly.
- The password is not recoverable from nBase. Rotation, recovery, dedicated secrets storage, audited workflows, failure reconciliation and role cleanup are future work.
- A partial failure may leave a role or database created; the project is marked failed. Investigate manually rather than deleting data.
- Do not use `docker compose down -v`.

# Phase 8 — Explicit PostgreSQL password rotation

For Docker projects provisioned with a dedicated database role (Phase 6+), the administrator can request a new random password:

```bash
curl -sS -X POST "http://localhost:8080/v1/projects/PROJECT_UUID/rotate-password" \
  -H "X-API-Key: $NBASE_API_KEY" \
  -o ~/nbase-rotated-secret.json
```

Run `umask 077` **before** creating the output file. Store the returned password securely, then delete the temporary file after transferring it to a secrets manager. Do not paste the JSON into chat, logs or tickets.

**WARNING:** This operation immediately invalidates the old PostgreSQL password. Any application using the old password will lose the ability to establish new database connections until its secret is updated. Existing connections may remain alive. Rotate only during a maintenance window if an application depends on the credentials.

The API returns the new password **once**. If the response is lost, a subsequent explicit rotation can issue a new password. Do not retry blindly. The endpoint is authenticated with the same shared admin API key used by the rest of the control plane; no RBAC or audit trail exists yet.

Legacy Phase 5 projects do not have a dedicated role and cannot use this endpoint. This endpoint does not modify those projects.

The API checks that the database owner matches the expected dedicated role and that the role has no superuser, CREATEDB or CREATEROLE privileges before rotating.

Future production requirements: persistent audited job state, secret-manager integration, role-based authorization, rotation scheduling, confirmation UI and reconciliation after interrupted operations.

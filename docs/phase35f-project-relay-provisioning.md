# Phase 35F — per-project relay provisioning scaffold

## Scope

This phase adds a **render-only** per-project Compose specification, not an active deployment. It is intentionally gated because current managed project gateways use image `nbase-project-gateway:phase22`, are attached only to the internal project network, and do not expose the Unix socket volume. The existing `GET /apps/{id}/` path still calls the worker's Docker-exec preview.

## What the scaffold enforces

- Strict lowercase UUID validation before using the project ID in Docker names.
- Dedicated Compose project `nbase-relay-<uuid-no-dashes>`.
- Dedicated **external** volume `nbase_relay_socket_<uuid-no-dashes>`, so rendering and Compose validation do not create a tenant socket.
- Relay never joins the tenant network and does not publish a host port.
- Token is supplied by environment (never embedded in the rendered file).
- Read-only container filesystem and socket mount, dropped Linux capabilities, no-new-privileges.
- No `up`, `down`, `docker run`, or mutation performed by the generator.

## Ubuntu validation (safe, no Docker changes)

From `deploy/docker`:

```bash
git fetch origin
git switch feat/project-relay-provisioning-phase35f
export PROJECT_ID="08b0c9dd-cbdf-409d-9bc5-41b754fac53e"
# NBASE_RELAY_TOKEN must already be exported; never paste it in logs.
bash render-project-relay.sh "$PROJECT_ID" > project-relay.generated.yaml
docker compose -f project-relay.generated.yaml config --quiet
rm project-relay.generated.yaml
```

**Note:** The generated file is written temporarily alongside the normal Compose file so relative build paths resolve correctly. Remove it after validation.

## Production cutover gates (not yet met)

1. Provision and bind the project-owned socket volume to a compatible project gateway, with safe ownership checks and no disruption to existing running proxy.
2. Provision relay with project-specific credentials and API/worker access controls; the lab shared token is not a production identity mechanism.
3. Prove relay cannot access another project's socket or tenant network.
4. Implement authenticated API-to-relay transport without exposing relay to untrusted callers.
5. Add opt-in canary routing, rollback, and tests proving existing Docker-exec route remains operational.

**Do not run** `docker compose up` for this scaffold yet. The external socket volume is deliberately not created here.

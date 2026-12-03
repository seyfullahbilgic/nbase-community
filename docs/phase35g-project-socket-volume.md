# Phase 35G — Project socket volume provisioning

## What is implemented

`deploy/docker/provision-project-socket-volume.sh` performs an exact-name lookup for the per-project Docker named volume `nbase_relay_socket_<uuid-without-dashes>`. By default it only checks. `--apply` creates a **new** named volume with labels `com.nbase.managed=true`, `com.nbase.project=<uuid>`, `com.nbase.kind=relay-socket`. If a volume exists, its name and all three labels must match; otherwise the script fails closed. It never deletes, replaces, mounts, or relabels an existing volume.

**Important:** This validates ownership *metadata*, not cryptographic authorization. The Docker socket remains privileged; the Docker worker is not a tenant-accessible service. No project gateway is currently connected to this new volume.

## Ubuntu test

```bash
cd ~/nBase
git fetch origin
git switch feat/project-socket-volume-phase35g
cd deploy/docker
export PROJECT_ID="08b0c9dd-cbdf-409d-9bc5-41b754fac53e"
bash provision-project-socket-volume.sh "$PROJECT_ID"
# Only after confirming the planned name:
bash provision-project-socket-volume.sh "$PROJECT_ID" --apply
# Verify idempotency:
bash provision-project-socket-volume.sh "$PROJECT_ID"
docker volume inspect "nbase_relay_socket_${PROJECT_ID//-/}" --format '{{json .Labels}}'
```

Expected: `PLAN` (first run if absent), then `PASS` on creation and repeat check. Do not paste credentials; volume labels contain only project UUID and management metadata.

## Explicitly out of scope

- No change to API `/apps/{id}/` or Docker-exec preview.
- No automatic gateway replacement, socket mount, relay container launch, host port, or token creation.
- No volume cleanup or rollback deletion. A volume with data is preserved.
- No runtime cross-project isolation claim until gateway mounting, socket permissions, relay identity and negative tests are implemented.

Next: validate gateway image/socket compatibility and safely attach a project-owned volume without altering existing production proxies.

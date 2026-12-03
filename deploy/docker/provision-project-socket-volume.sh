#!/usr/bin/env bash
# Phase 35G: create or verify an owned per-project Docker named volume.
# Default is read-only inspection. --apply explicitly permits volume creation.
set -euo pipefail

usage() {
  echo "usage: bash provision-project-socket-volume.sh <lowercase-project-uuid> [--apply]" >&2
  exit 2
}
[[ $# -ge 1 && $# -le 2 ]] || usage
id="$1"
[[ "$id" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || usage
mode="${2:---check}"
[[ "$mode" == "--check" || "$mode" == "--apply" ]] || usage
suffix="${id//-/}"
name="nbase_relay_socket_${suffix}"

command -v docker >/dev/null 2>&1 || { echo "FAIL: docker CLI unavailable" >&2; exit 1; }
# Use exact name matching: never infer ownership from a prefix or partial name.
verify() {
  local actual owner managed kind
  actual="$(docker volume inspect "$name" --format '{{.Name}}')" || return 1
  owner="$(docker volume inspect "$name" --format '{{index .Labels "com.nbase.project"}}')" || return 1
  managed="$(docker volume inspect "$name" --format '{{index .Labels "com.nbase.managed"}}')" || return 1
  kind="$(docker volume inspect "$name" --format '{{index .Labels "com.nbase.kind"}}')" || return 1
  if [[ "$actual" != "$name" || "$owner" != "$id" || "$managed" != "true" || "$kind" != "relay-socket" ]]; then
    echo "FAIL: volume exists but ownership labels do not match; refusing to use $name" >&2
    exit 1
  fi
  echo "PASS: owned project socket volume verified: $name"
}
# Distinguish a missing volume from daemon failure by listing exact names.
existing="$(docker volume ls --format '{{.Name}}')" || { echo "FAIL: cannot list Docker volumes" >&2; exit 1; }
if grep -Fxq -- "$name" <<<"$existing"; then
  verify
  exit 0
fi
if [[ "$mode" == "--check" ]]; then
  echo "PLAN: volume absent; --apply would create $name with project ownership labels"
  exit 0
fi
# Docker create is idempotent by name; always verify ownership afterwards.
# If another process creates a conflicting volume, verification fails closed.
docker volume create \
  --label "com.nbase.managed=true" \
  --label "com.nbase.project=$id" \
  --label "com.nbase.kind=relay-socket" \
  "$name" >/dev/null
verify

#!/usr/bin/env bash
# Render a per-project relay Compose specification; no Docker mutations.
set -euo pipefail
id="${1:-}"
if [[ ! "$id" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]; then
  echo "usage: bash render-project-relay.sh <lowercase-project-uuid>" >&2
  exit 2
fi
suffix="${id//-/}"
cat <<YAML
# Phase 35F: configuration only. Do NOT deploy until project socket
# provisioning, gateway compatibility and per-project authorization are ready.
name: nbase-relay-${suffix}
services:
  relay:
    build: ../../apps/relay
    image: nbase-project-relay:phase35e
    environment:
      NBASE_RELAY_TOKEN: \${NBASE_RELAY_TOKEN:?Set a 32+ character NBASE_RELAY_TOKEN}
    volumes:
      - type: volume
        source: project-socket
        target: /run/nbase-proxy
        read_only: true
    networks:
      - relay-control
    read_only: true
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    restart: "no"
volumes:
  project-socket:
    external: true
    name: nbase_relay_socket_${suffix}
networks:
  relay-control:
    driver: bridge
YAML

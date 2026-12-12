#!/usr/bin/env bash
# import.sh — import the versioned ops flows into the local n8n sidecar.
# Flows are the source of truth in git (ops/n8n/flows/*.json); re-running
# is idempotent-ish: n8n imports as new workflows, so activate each once
# in the UI after first import (or use the n8n REST API to activate).
set -euo pipefail
CONTAINER="${N8N_CONTAINER:-$(docker ps --format '{{.Names}}' | grep n8n | head -1)}"
[ -n "$CONTAINER" ] || { echo "no running n8n container found" >&2; exit 1; }

DIR="$(cd "$(dirname "$0")" && pwd)/flows"
for f in "$DIR"/*.json; do
    echo "importing $(basename "$f")"
    docker exec -i "$CONTAINER" n8n import:workflow --input=/dev/stdin < "$f"
done
echo "done. Activate workflows in http://127.0.0.1:5678 (basic auth)."

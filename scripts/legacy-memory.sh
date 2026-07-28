#!/usr/bin/env bash
set -euo pipefail

# Legacy compatibility wrapper for pre-Ralleh-Memory scripts.
# Routes writes/search through rmemctl when rmemd is healthy.
# Falls back to LEGACY_MEMORY_SCRIPT when provided.

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CONFIG_PATH="${RALLEH_MEMORY_CONFIG:-$ROOT_DIR/configs/example.yaml}"
RMEMCTL="${RMEMCTL_BIN:-$ROOT_DIR/bin/rmemctl}"
LEGACY_SCRIPT="${LEGACY_MEMORY_SCRIPT:-}"

if [[ $# -lt 1 ]]; then
  echo "usage: legacy-memory.sh <search|curate|get|history|correct|deprecate|ingest> [args...]" >&2
  exit 2
fi

command="$1"
shift

if [[ -x "$RMEMCTL" ]] && "$RMEMCTL" health --config "$CONFIG_PATH" >/dev/null 2>&1; then
  exec "$RMEMCTL" "$command" --config "$CONFIG_PATH" "$@"
fi

if [[ -n "$LEGACY_SCRIPT" ]]; then
  exec "$LEGACY_SCRIPT" "$command" "$@"
fi

echo "rmemd unavailable and no LEGACY_MEMORY_SCRIPT configured" >&2
exit 1

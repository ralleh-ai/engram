#!/usr/bin/env bash
set -euo pipefail

PREFIX="${PREFIX:-/usr/local}"
CONFIG_DIR="${CONFIG_DIR:-/etc/engram}"
DATA_DIR="${DATA_DIR:-/var/lib/engram}"
SYSTEMD_DIR="${SYSTEMD_DIR:-/etc/systemd/system}"
DRY_RUN="${DRY_RUN:-0}"
DEFAULTS_FILE="${DEFAULTS_FILE:-/etc/default/engramd}"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

run() {
  if [[ "$DRY_RUN" == "1" ]]; then
    printf '[dry-run] %q ' "$@"
    printf '\n'
  else
    "$@"
  fi
}

run install -d -m 0755 "$PREFIX/bin" "$CONFIG_DIR" "$DATA_DIR" "$SYSTEMD_DIR"

if [[ -x "$repo_root/bin/engramd" ]]; then
  run install -m 0755 "$repo_root/bin/engramd" "$PREFIX/bin/engramd"
fi
if [[ -x "$repo_root/bin/engramctl" ]]; then
  run install -m 0755 "$repo_root/bin/engramctl" "$PREFIX/bin/engramctl"
fi

if [[ ! -f "$CONFIG_DIR/engram.yaml" ]]; then
  run install -m 0644 "$repo_root/configs/example.yaml" "$CONFIG_DIR/engram.yaml"
fi

run install -m 0644 "$repo_root/deploy/systemd/engramd.service" "$SYSTEMD_DIR/engramd.service"
if [[ ! -f "$DEFAULTS_FILE" ]]; then
  run install -D -m 0644 "$repo_root/deploy/systemd/engramd.env.example" "$DEFAULTS_FILE"
fi

echo "ENGRAM installed. Review $DEFAULTS_FILE (and optionally $CONFIG_DIR/engram.yaml), then run:"
echo "  systemctl daemon-reload"
echo "  systemctl enable --now engramd"

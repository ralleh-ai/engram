#!/usr/bin/env bash
set -euo pipefail

PREFIX="${PREFIX:-/usr/local}"
CONFIG_DIR="${CONFIG_DIR:-/etc/rmem}"
DATA_DIR="${DATA_DIR:-/var/lib/rmem}"
SYSTEMD_DIR="${SYSTEMD_DIR:-/etc/systemd/system}"
DRY_RUN="${DRY_RUN:-0}"
DEFAULTS_FILE="${DEFAULTS_FILE:-/etc/default/rmemd}"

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

if [[ -x "$repo_root/bin/rmemd" ]]; then
  run install -m 0755 "$repo_root/bin/rmemd" "$PREFIX/bin/rmemd"
fi
if [[ -x "$repo_root/bin/rmemctl" ]]; then
  run install -m 0755 "$repo_root/bin/rmemctl" "$PREFIX/bin/rmemctl"
fi

if [[ ! -f "$CONFIG_DIR/rmem.yaml" ]]; then
  run install -m 0644 "$repo_root/configs/example.yaml" "$CONFIG_DIR/rmem.yaml"
fi

run install -m 0644 "$repo_root/deploy/systemd/rmemd.service" "$SYSTEMD_DIR/rmemd.service"
if [[ ! -f "$DEFAULTS_FILE" ]]; then
  run install -D -m 0644 "$repo_root/deploy/systemd/rmemd.env.example" "$DEFAULTS_FILE"
fi

echo "Ralleh Memory (rmem) installed. Review $DEFAULTS_FILE (and optionally $CONFIG_DIR/rmem.yaml), then run:"
echo "  systemctl daemon-reload"
echo "  systemctl enable --now rmemd"

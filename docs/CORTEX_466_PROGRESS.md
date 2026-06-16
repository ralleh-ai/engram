# CORTEX #466 Progress

Status: ✅ Done
Date: 2026-06-16

## Delivered
- Established Docker Compose as the canonical deployment/runtime path in documentation.
- Added a derived systemd path that supervises the same Compose runtime:
  - Updated `deploy/systemd/engramd.service` to run `docker compose` (`up/down/reload`) from `ENGRAM_COMPOSE_DIR`.
  - Added `deploy/systemd/engramd.env.example` for `/etc/default/engramd` overrides.
- Updated operator docs to match containerized operations:
  - `docs/RUNBOOK.md` install/upgrade/triage/backup/restore/reindex examples now use Compose-first workflows.
  - `README.md` quick-start now labels Compose as canonical and documents the systemd-derived path.
- Kept local binary path documented for contributor/dev workflows.
- Updated install artifact behavior:
  - `scripts/install.sh` now installs systemd compose env defaults and no longer hard-fails when local binaries are missing.

## Compatibility
- Application APIs and runtime behavior remain unchanged.
- Changes are deployment/documentation focused and incremental.

## Verification
- Documentation/artifact consistency verified by inspection:
  - `deploy/systemd/engramd.service`
  - `deploy/systemd/engramd.env.example`
  - `docs/RUNBOOK.md`
  - `README.md`
  - `scripts/install.sh`
- No Go source code was touched, so `go test ./...` was not required for this change set.

# CORTEX #464 Progress

Status: ✅ Done
Date: 2026-06-16

## Delivered
- Added long-term store abstraction:
  - `internal/longterm.Store` interface for semantic vector backends.
- Added postgres+pgvector adapter:
  - `internal/storage/pgvector/Store` implementing long-term vector operations (`EnsureCollection`, `Upsert`, `Search`).
  - Safe schema setup with extension/table/index creation.
  - Migration safety guard for existing vector dimension mismatch.
- Added feature-flag/config plumbing:
  - `feature.long_term_pgvector`
  - `storage.postgres_url`, `storage.postgres_schema`, `storage.postgres_table`
  - environment overrides for all above.
- Added fallback behavior in runtime wiring:
  - If pgvector is enabled but init/ensure fails, service falls back to existing qdrant path.
  - Existing sqlite path remains unchanged and backward-compatible.
- Added tests:
  - `internal/storage/pgvector/store_test.go`
  - extended config validation/override coverage in `internal/config/config_test.go`.

## Verification
- `go test ./...` passed green.

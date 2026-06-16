# CORTEX #465 Progress

Status: ✅ Done
Date: 2026-06-16

## Delivered
- Expanded observability with Prometheus + OpenTelemetry instrumentation across key paths while keeping APIs stable:
  - `store` path: `internal/curate.Service.Curate`
  - `search` path: `internal/retrieve.Service.Search`
  - `graph` path: `internal/retrieve.Service.Graph`
  - `promote` path: `internal/promotion.Service.Consider`
  - `dream` path: `internal/dream.Service.RunCycle`
  - `summarize` path: dream summary creation loop in `RunCycle`
- Added new telemetry package:
  - `internal/telemetry/observability.go`
  - Prometheus metrics:
    - `engram_operation_total{operation,status}`
    - `engram_operation_duration_seconds{operation}`
  - OTEL spans emitted using `otel.Tracer("engram")`.
- Expanded `/metrics` output to include gathered Prometheus exposition from registered collectors, preserving existing quality metric lines.
- Added tests:
  - `internal/telemetry/observability_test.go`

## Compatibility
- Existing API routes and payloads are unchanged.
- Existing behavior remains backward-compatible; observability additions are additive.

## Verification
- `go test ./...` passed green.

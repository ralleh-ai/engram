# CORTEX #467 Progress

Status: ✅ Done
Date: 2026-06-16

## Delivered
- Added incremental benchmark coverage without changing production behavior:
  - `internal/embedding/hash_benchmark_test.go`
    - `BenchmarkHashProviderEmbed` (embedding throughput)
  - `internal/retrieve/service_benchmark_test.go`
    - `BenchmarkServiceSearchLatency` (search latency path with realistic result volume)
  - `internal/promotion/service_benchmark_test.go`
    - `BenchmarkPromotionConsiderThroughput` (promotion scoring + candidate queue throughput)
  - `internal/dream/service_benchmark_test.go`
    - `BenchmarkRunCycleDuration` (dream cycle end-to-end duration)
  - `internal/storage/sqlite/graph_benchmark_test.go`
    - `BenchmarkGraphTraversal` (graph traversal over seeded object/edge set)
  - `internal/storage/redis/working_memory_benchmark_test.go`
    - `BenchmarkPayloadJSONMarshalRedisPath`, `BenchmarkSessionAndQueueKeyFormatting`
  - `internal/storage/pgvector/store_benchmark_test.go`
    - `BenchmarkVectorLiteralEncoding`, `BenchmarkSearchFilterParsing`, `BenchmarkPayloadJSONMarshalPgvectorPath`
- Added runnable benchmark documentation:
  - `benchmarks/README.md` with quick subset + per-area commands.

## Notes on Redis-vs-pgvector comparison scope
- Included in-repo, dependency-light comparison points focused on shared hot-path costs that are feasible without external service orchestration:
  - payload serialization cost in Redis path vs pgvector payload path
  - pgvector query-prep helpers (vector literal + filter parse)
- Full networked store-vs-store latency under live Redis/Postgres can be added later as environment-backed integration benchmarks.

## Verification
- `go test ./...` passes.
- Benchmarks compile/run via targeted `go test -run '^$' -bench ...` commands.

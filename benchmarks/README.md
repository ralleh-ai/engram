# Benchmark Suite (CORTEX #467)

This repo now includes practical incremental benchmarks for:
- embedding throughput (`internal/embedding`)
- search latency (`internal/retrieve`)
- promotion throughput (`internal/promotion`)
- dream cycle duration (`internal/dream`)
- graph traversal (`internal/storage/sqlite`)
- Redis-vs-pgvector relevant in-repo paths (`internal/storage/redis`, `internal/storage/pgvector`)

## Quick subset (fast)

```bash
go test ./internal/embedding ./internal/retrieve ./internal/promotion ./internal/dream ./internal/storage/sqlite ./internal/storage/redis ./internal/storage/pgvector \
  -run '^$' \
  -bench 'Benchmark(HashProviderEmbed|ServiceSearchLatency|PromotionConsiderThroughput|RunCycleDuration|GraphTraversal|PayloadJSONMarshalRedisPath|PayloadJSONMarshalPgvectorPath)$' \
  -benchmem -count=1
```

## Per-area examples

```bash
go test ./internal/embedding -run '^$' -bench BenchmarkHashProviderEmbed -benchmem -count=1
go test ./internal/retrieve -run '^$' -bench BenchmarkServiceSearchLatency -benchmem -count=1
go test ./internal/promotion -run '^$' -bench BenchmarkPromotionConsiderThroughput -benchmem -count=1
go test ./internal/dream -run '^$' -bench BenchmarkRunCycleDuration -benchmem -count=1
go test ./internal/storage/sqlite -run '^$' -bench BenchmarkGraphTraversal -benchmem -count=1
go test ./internal/storage/redis ./internal/storage/pgvector -run '^$' -bench 'Benchmark(PayloadJSONMarshalRedisPath|PayloadJSONMarshalPgvectorPath)' -benchmem -count=1
```

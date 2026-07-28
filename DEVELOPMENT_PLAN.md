# Ralleh Memory v1 Development Plan

Status: active
Target: v1.0.0 production-ready local memory service for AILEUN/OpenClaw client VPS deployments.

## Release definition

Ralleh Memory v1 is shippable when a VPS can install `rmemd` + `rmemctl`, ingest memory events, curate governed memory objects, retrieve cited memory through hybrid search, survive restarts, expose quality/health signals, and pass backup/restore and CI release gates.

## Non-negotiables

- No memory write without source refs.
- No retrieval response without confidence and citations.
- No schema change without migration.
- No silent deprecations.
- No sensitive data persistence without explicit policy.
- All worker operations must be idempotent and checkpointed.
- All release claims require green local gates and green GitHub CI.

## Milestone 0 — Current baseline

Complete:

- Go repo scaffold.
- `rmemd` and `rmemctl` binaries.
- SQLite store and migrations.
- Event ingest API.
- Memory curate/search/correct/deprecate/history APIs.
- Governance rules for source refs, classifications, correction/deprecation reasons, high-confidence force gates.
- Hash-chain audit event trail.
- Quality metrics API and CLI command.
- HTTP integration tests.
- CI gates for fmt, tidy, vet, test, race, staticcheck, govulncheck, build.

## Milestone 1 — Complete local API + CLI surface

Goal: make v1 service operable without custom curl calls.

Tasks:

- Add `GET /v1/memory/{id}`.
- Add API tests for direct fetch and not-found behavior.
- Add API-backed `rmemctl` commands:
  - `health`
  - `ingest`
  - `curate`
  - `search`
  - `get`
  - `correct`
  - `deprecate`
  - `history`
- Keep existing direct local commands:
  - `migrate`
  - `status`
  - `quality`
- Add machine-readable JSON output for API commands.
- Update README examples.

Exit gates:

- `go test ./...`
- `go vet ./...`
- `staticcheck ./...`
- `govulncheck ./...`
- `go test -race ./...`
- `make build`
- GitHub CI green.

## Milestone 2 — Contracts, schemas, and ledger completeness

Goal: formalize memory state beyond the bootstrap tables.

Tasks:

- Enforce canonical memory object taxonomy:
  - `fact`
  - `preference`
  - `decision`
  - `project_context`
  - `contact_context`
  - `workflow_pattern`
  - `lesson`
  - `report_insight`
- Add `scope` and `provenance_hash` to memory objects through migration.
- Add tables:
  - `memory_candidates`
  - `knowledge_links`
  - `pattern_signals`
  - `improvement_suggestions`
  - `adaptation_actions`
  - `adaptation_verifications`
  - `evolution_reports`
- Add schema migration tests and fixture migration from empty DB.
- Add import/export format for memory objects.

Exit gates:

- Migration tests cover fresh DB and upgraded DB.
- Contract tests reject invalid taxonomy/scope/source/classification.

## Milestone 3 — Safety and governance hardening

Goal: prevent unsafe memory writes by default.

Tasks:

- Add secret detection for ingest and curate payloads.
- Add basic PII/sensitive data classifier.
- Add explicit classification policy for public/internal/confidential/secret-like data.
- Reject secret-like persistence unless a future policy explicitly permits it.
- Add signed mutation envelope verifier abstraction.
- Add role/read-scope model for future multi-actor access.
- Add audit entries for policy rejections.

Exit gates:

- Tests for common tokens/secrets/passwords/API keys/private keys.
- Tests for allowed vs rejected classifications.
- No raw secret fixtures committed.

## Milestone 4 — Qdrant semantic index + hybrid retrieval

Goal: make Ralleh Memory real semantic memory, not just SQLite text search.

Tasks:

- Implement Qdrant client adapter.
- Implement embedding provider abstraction.
- Add index document model with deterministic vector IDs.
- Add embedding/index worker.
- Add hybrid retrieval:
  - vector similarity
  - SQLite metadata filters
  - recency weighting
  - confidence weighting
- Add retrieval diagnostics:
  - rank source
  - score components
  - citation coverage
  - confidence distribution
- Add Qdrant integration tests, preferably testcontainer/local optional gate.

Exit gates:

- Search returns cited semantic hits for non-exact terms.
- Retrieval p95 baseline measured locally.
- Tests run without Qdrant by default and with Qdrant when enabled.

## Milestone 5 — Worker runtime and reliability

Goal: durable autonomous processing.

Tasks:

- Implement worker manager lifecycle with graceful shutdown.
- Add durable job/checkpoint tables.
- Implement workers:
  - ingest worker
  - curation worker
  - embedding/index worker
  - consolidation worker
  - quality eval worker
  - cleanup/retention worker
- Add retry/dead-letter state.
- Add idempotency keys and checkpoint replay tests.

Exit gates:

- Worker restart/replay tests pass.
- Failed jobs move to dead-letter with reason.
- No duplicate memory/index writes on replay.

## Milestone 6 — Quality evaluation and observability

Goal: v1 can prove memory quality is measurable.

Tasks:

- Add precision@k evaluation harness with fixtures.
- Add historical replay fixture support.
- Add SLO metrics:
  - ingest lag p95
  - retrieval p95
  - consolidation freshness
  - correction apply latency
  - stale-memory rate
- Add `/v1/quality/report` or CLI report command.
- Add OpenTelemetry-compatible metrics path or structured metrics export.

Exit gates:

- Quality report generated from fixture corpus.
- SLO values visible from CLI/API.

## Milestone 7 — Legacy script compatibility and cutover

Goal: OpenClaw memory scripts can route through Ralleh Memory without breaking current workflows.

Tasks:

- Add compatibility wrappers for existing JS memory scripts.
- Route new writes through `rmemd` where possible.
- Add old-vs-new parity tests for search output shape.
- Keep read-only debug scripts during transition.
- Document fallback behavior if `rmemd` is unavailable.

Exit gates:

- Existing memory workflows still pass.
- Ralleh Memory-backed search returns equivalent or better cited results.

## Milestone 8 — Production packaging and release

Goal: installable, operable v1.

Tasks:

- Add systemd service unit.
- Add install/upgrade script.
- Add config template and validation command.
- Add backup/restore commands.
- Add SQLite integrity check command.
- Add release build script with checksums.
- Add release notes.
- Add operator runbook:
  - install
  - upgrade
  - rollback
  - backup/restore
  - incident triage
- Tag `v1.0.0` after all gates pass.

Exit gates:

- Fresh install smoke test passes.
- Upgrade smoke test passes.
- Backup/restore smoke test passes.
- GitHub CI green.
- Release artifacts generated and verified.

## Milestone 9 — Code review remediation (2026-07-28 review)

Goal: close correctness, honesty, and scaling gaps identified in the 2026-07-28 code review before further feature work.

### 9.1 Search integrity — stop calling hash-of-tokens "semantic"

- Rename/relabel `HashProvider` output paths so nothing user-facing (API responses, docs, `retrieval_source` values) claims "semantic" for the hash fallback.
- Add a startup log warning (and `/v1/health` flag) when the active embedding provider is the hash fallback rather than Qdrant/pgvector.
- Decide default provider policy: prefer real embedding/Qdrant path by default where configured; hash provider explicitly documented as degraded offline fallback only.
- Add a test asserting hash-provider search results are never tagged `retrieval_source=semantic` or equivalent.

Exit gate: no code path or doc claims semantic similarity for hashed bag-of-words vectors.

### 9.2 Event hash chain transactional integrity

- Wrap `appendMemoryObjectEvent`'s prev-hash read + insert in a single `BEGIN IMMEDIATE` transaction (or equivalent) so concurrent mutations on the same `object_id` cannot fork the chain.
- Replace the silently-swallowed `QueryRowContext(...).Scan(&prevHash)` error with explicit handling: distinguish "no prior event" (genesis, fine) from a real read error (must fail the mutation, not silently treat as genesis).
- Add a concurrency test (parallel corrections on one object_id) asserting the chain never forks and errors surface instead of being swallowed.

Exit gate: `go test -race` includes a concurrent-append test; chain fork is structurally impossible, not incidental.

### 9.3 SQLite concurrency and search scaling

- Add `_pragma=journal_mode(WAL)` to the SQLite DSN.
- Reassess `SetMaxOpenConns(1)`: move to WAL + bounded multi-reader/single-writer pool sized to `Ingestion.WorkerCount`, or document explicitly why single-conn is intentional if kept.
- Replace leading-wildcard `LIKE '%text%'` full-table-scan search with SQLite FTS5 virtual table (or equivalent indexed text search) for `content`/`type`/`classification`.
- Add a benchmark (reuse existing `_benchmark_test.go` pattern already used elsewhere in the repo) measuring search latency at 1k/10k/100k memory objects before/after FTS5.

Exit gate: search latency benchmark checked in; worker pool sized >1 shows measured throughput gain, not just goroutine count.

### 9.4 Validation order fix — confidence before importance

- In `MemoryObject.NormalizeAndValidate`, reorder so `Confidence` is validated/defaulted *before* `Importance` falls back to it.
- Add a unit test: both fields invalid/unset → importance must equal the *corrected* default confidence (0.7), not a pre-correction value.

Exit gate: existing `internal/models/memory_test.go` gains a regression test for this ordering.

### 9.5 Rate limiter and client-ID trust hardening

- Add eviction/TTL sweep for the in-memory rate limiter's `clients` map so it cannot grow unbounded over process lifetime.
- Gate `X-Forwarded-For`/`X-Real-IP` trust behind an explicit config flag (e.g. `server.trust_proxy_headers`); default to `RemoteAddr` only unless enabled, since default bind is loopback-only.
- Add a test for map growth bound and for header-trust default-off behavior.

Exit gate: rate limiter memory is bounded; header spoofing cannot bypass limits under default config.

### 9.6 Query-parameter parsing consistency

- Decide and document one policy for malformed query params (`limit`, `min_confidence`, `depth`, etc.): either 400 on parse failure or explicit documented silent-default behavior.
- Apply consistently across `routes.go` (currently silently keeps zero-value default on parse error, inconsistent with the strict single-JSON-value body decoding).

Exit gate: routes tests cover malformed numeric query params per the chosen policy.

Exit gates (milestone-level):

- All items 9.1–9.6 landed with tests.
- Local gates pass: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.
- `DEVELOPMENT_PLAN.md` iteration log updated per slice, consistent with existing milestones.

## Milestone 10 — Modernization: real embeddings, reranking, consolidation quality, reindex performance

Goal: close the relevancy/efficiency gaps identified in the 2026-07-28 modernization review — wire a real embedding backend, add optional rerank, add dedup/contradiction detection to consolidation, and speed up reindex.

### 10.1 Real embedding provider (ollama / openai_compatible)

- Add `internal/embedding/http.go`: `OllamaProvider` (calls Ollama's `/api/embeddings`) and `OpenAICompatibleProvider` (calls `/v1/embeddings`), both implementing an `EmbedContext(ctx, text) ([]float32, error)` path so network/decode failures surface as errors instead of silently returning empty vectors.
- Add `embedding.Config` + `embedding.NewProvider(cfg, vectorSize)` factory selecting `hash` (default) | `ollama` | `openai_compatible`.
- Wire `EmbeddingConfig` into top-level `config.Config` (`embedding.provider`/`model`/`base_url`/`api_key` YAML fields, `RALLEH_MEMORY_EMBEDDING_*` env overrides). `Validate()` requires `base_url`+`model` for real providers and rejects unknown provider names at config-load time (fail fast, not silent fallback).
- Add `newEmbedder(cfg)` factory in `cmd/rmemctl/main.go` and inline construction in `cmd/rmemd/main.go`, wiring the configured embedder into every `index.Service` construction site (reindex, import, dream cycle, doctor, repair) instead of hardcoding `embedding.NewHashProvider`.
- `internal/index/service.go`: `IndexMemory`/`SearchSemantic` now prefer the context-aware `EmbedContext` path when the embedder supports it, falling back to the plain `Embed` method for `HashProvider`; embedding errors now propagate to the caller instead of being swallowed.
- Preserved existing Milestone 9.1 behavior: `HashProvider.IsHashFallback()` still reports `true`, `/v1/health`'s `embedding.hash_fallback_active` flag and the `retrieval_source=*_hash_fallback` labeling are unaffected — hash remains an explicit degraded offline-only fallback, never labeled semantic.

Exit gate: real embedding provider selectable via config, fails fast on misconfiguration, covered by `httptest`-mocked unit tests (no live external API required for CI).

### 2026-07-28 — 10.1 Real embedding provider

Completed:
- Added `internal/embedding/http.go` (`OllamaProvider`, `OpenAICompatibleProvider`, `embedding.Config`, `embedding.NewProvider`).
- Added `internal/embedding/http_test.go`: `httptest`-mocked coverage for both providers (happy path, non-2xx status, empty-vector response, missing-auth-header behavior, misconfiguration errors) plus `NewProvider` selection tests (default hash, explicit hash, ollama, openai_compatible, unknown provider).
- Added `EmbeddingConfig` to `internal/config/config.go` with YAML tag `embedding`, `Defaults()` setting `Provider: "hash"`, `ApplyEnv()` reading `RALLEH_MEMORY_EMBEDDING_{PROVIDER,MODEL,BASE_URL,API_KEY}`, and `Validate()` requiring `base_url`+`model` for `ollama`/`openai_compatible` and rejecting unsupported provider names.
- Added `internal/config/config_test.go` coverage: rejects invalid provider name, rejects real provider missing base_url/model, accepts default hash provider, accepts real provider with base_url+model set, and env-override test for all four `RALLEH_MEMORY_EMBEDDING_*` variables.
- Added `newEmbedder(cfg)` in `cmd/rmemctl/main.go`, replacing five hardcoded `embedding.NewHashProvider(...)` call sites (`runImport`, `runReindex`, `runDreamCycle`, `runDoctor`, `runRepair`) with the configured embedder; misconfiguration is a fatal error (`log.Fatalf`) consistent with other CLI init failures in this file.
- `cmd/rmemd/main.go`: constructs the configured embedder once at startup (fatal on misconfiguration) and passes it into both the pgvector and Qdrant `index.Service` construction paths, replacing hardcoded hash providers.
- `internal/index/service.go`: added `embedderCtx` interface and `Service.embed(ctx, text)` helper that prefers `EmbedContext` when the embedder supports it (real providers) and falls back to plain `Embed` (HashProvider, which cannot fail); `IndexMemory`/`SearchSemantic` now return wrapped embedding errors instead of silently indexing/searching with a zero vector.
- Updated `README.md`: added `embedding:` block to the example config, a new "Embedding provider configuration" section documenting the hash/ollama/openai_compatible providers and fail-fast misconfiguration behavior, and the four new `RALLEH_MEMORY_EMBEDDING_*` environment overrides in the supported-overrides list.

Verification:
- `gofmt -l` clean on all files touched this slice (pre-existing unformatted files elsewhere in the repo — `internal/govern/service_test.go`, `internal/models/graph.go`, `internal/promotion/service_benchmark_test.go`, `internal/retrieve/service_benchmark_test.go`, `internal/storage/pgvector/store_benchmark_test.go`, `internal/storage/redis/working_memory_benchmark_test.go`, `pkg/contracts/contracts.go` — left untouched, out of scope for this slice).
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass, all packages.
- `go test -race ./...` — pass, all packages.
- `make build` — pass.
- `staticcheck`/`govulncheck`: not installed in this environment; skipped, consistent with the same gap noted in the Milestone 9 iteration log entries.
- Committed to local branch `modernization-1-4` (not pushed, not merged): commit `feat(embedding): add real embedding provider (ollama/openai_compatible)`.

Follow-ups (separate slices, not in this commit):
- 10.2 rerank stage on top-k hybrid results.
- 10.3 dedup + contradiction flagging in dream/promotion consolidation.
- 10.4 batched + hash-cached embedding upserts for reindex, with corpus-size benchmarks.

### 2026-07-28 — 10.2 Rerank stage

Completed:
- Added `internal/rerank/rerank.go`: `Reranker` interface (`Rerank(ctx, query, candidates) ([]retrieve.SearchResult, error)`), `NoopReranker` (default passthrough), `Config` + `NewReranker(cfg)` factory selecting `http` (only supported provider) when `Enabled` is true, and `HTTPReranker`, a generic HTTP-based implementation with a documented wire contract (POST query + `{id, text}` candidates; accepts either a `scores` array aligned to request order, or an explicit `results` array of `{id, score}` reorderings) so no single vendor is hardcoded.
- `HTTPReranker.Rerank` degrades gracefully on any transport error, non-2xx status, or malformed/mismatched response: it returns the original pre-rerank candidate ordering unchanged plus a wrapped error, never crashing or silently swallowing the failure.
- `internal/retrieve/service.go`: added a local `Reranker` interface (avoids an import cycle with `internal/rerank`), `Service.SetReranker(...)`, and an `applyRerank` step in `Search` that hands the top ~20 (`rerankCandidateWindow`) hybrid (vector + FTS/memory) results to the configured reranker before the existing event-append/limit logic runs. Consistent with the existing `rank_score`/`retrieval_source` diagnostic pattern: successful reranking tags results `rank_source: "hybrid"` (plus `rerank_score` per item); reranker failure tags the pre-rerank results `rank_source: "hybrid_degraded_rerank_failed"` plus a `rerank_error` string and preserves the original ordering; when no reranker is configured (default), no `rank_source` field is added at all and behavior is byte-for-byte unchanged from before this slice.
- Added `RetrievalConfig`/`RerankConfig` to `internal/config/config.go` with YAML tag `retrieval.rerank`, `ApplyEnv()` reading `RALLEH_MEMORY_RERANK_{ENABLED,PROVIDER,BASE_URL,MODEL,API_KEY,TIMEOUT_MS}`, and `Validate()` requiring `base_url` when `retrieval.rerank.enabled=true` and rejecting unsupported provider names — mirroring the `EmbeddingConfig` pattern from 10.1.
- Wired reranker construction into `cmd/rmemd/main.go`: when `cfg.Retrieval.Rerank.Enabled` is true, constructs the configured reranker (fatal on misconfiguration, consistent with other startup init failures) and calls `retrieveSvc.SetReranker(...)`; when disabled (default), `SetReranker` is never called, so `Service.reranker` stays `nil` and `applyRerank` is a no-op passthrough.
- Added `internal/rerank/rerank_test.go`: `httptest`-mocked coverage for `NewReranker` provider selection (disabled → noop, unknown provider error, http missing base_url error), the scores-form and results-form response parsing (including per-item reordering and score propagation), endpoint-failure graceful degradation (500 status), malformed-response graceful degradation, scores-length-mismatch graceful degradation, and empty-candidates no-op.
- Added `internal/retrieve/service_test.go` coverage using a `fakeReranker`: reranking changes result order and tags `rank_source: "hybrid"`; no reranker configured is an exact passthrough with no `rank_source` field added; reranker error degrades gracefully to the pre-rerank ordering with `rank_source: "hybrid_degraded_rerank_failed"` and a `rerank_error` diagnostic, without failing `Search`.
- Updated `README.md`: added a `retrieval.rerank` YAML block to the example config, a new "Rerank stage (optional)" section documenting the wire contract (scores form / results form), graceful-degradation behavior, and diagnostic `rank_source` values, and the six new `RALLEH_MEMORY_RERANK_*` environment overrides in the supported-overrides list.

Verification:
- `gofmt -l` clean on all files touched this slice (same pre-existing unformatted files noted in the 10.1 entry above were left untouched, out of scope for this slice; a concurrent in-progress slice in this shared worktree was also touching unrelated `internal/dream`/`internal/storage/sqlite` embedding-cache files at the time of this work — not touched or reviewed by this slice).
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass, all packages (including the pre-existing `cmd/rmemctl TestRunDreamCycleEnqueueAndDoctor` test, which passed on this run).
- `go test -race ./...` — pass, all packages.
- `make build` — pass.
- `staticcheck`/`govulncheck`: not installed in this environment; skipped, consistent with the same gap noted in the Milestone 9/10.1 entries.
- Committed to local branch `modernization-1-4` (not pushed, not merged).

Follow-ups (separate slices, not in this commit):
- 10.3 dedup + contradiction flagging in dream/promotion consolidation.
- 10.4 batched + hash-cached embedding upserts for reindex, with corpus-size benchmarks.
### 10.4 Batched + hash-cached embedding upserts for reindex

- Add `index.Service.IndexMemories(ctx, objects, cache, batchSize)`: embeds and upserts multiple memory objects per call instead of one `IndexMemory` call per object in a loop. Within each batch (default `DefaultBatchSize = 64`), embedding calls run with up to `DefaultEmbedConcurrency = 8` goroutines in flight, then the resulting points are upserted to the vector store in a single `Upsert` call per batch instead of one per object.
- Add `index.EmbeddingCache` interface (`Get`/`Put` keyed by object ID) and `index.ContentHash(obj)` (sha256 of the same `memoryText(obj)` string used as embedding input). `IndexMemories` skips re-embedding/re-upserting any object whose current content hash matches a cached entry with the same point ID and vector size — only new or changed objects are processed.
- Add `internal/storage/sqlite` `EmbeddingCacheStore` (implements `index.EmbeddingCache`) backed by a new `embedding_cache` table (`internal/migrations/0011_embedding_cache.sql`), storing `object_id`, `content_hash`, `point_id`, `vector_size`, `updated_at`.
- Wire `IndexMemories` + the sqlite-backed cache into `rmemctl reindex` (`runReindex` in `cmd/rmemctl/main.go`), replacing the prior one-object-per-`IndexMemory`-call loop; the CLI now reports `embedded_count`/`skipped_count` alongside `indexed_count`.
- Note on "batching" scope: the minimal Ollama/OpenAI-compatible embeddings endpoints this client targets do not expose a true multi-text batch-embedding request shape, so "batched" for HTTP embedding providers means pipelining several concurrent single-item `EmbedContext` calls per Qdrant upsert batch, not one HTTP request carrying many texts. The `HashProvider` embeds synchronously in-process (no network call), so concurrency there only overlaps CPU-bound hashing work. Qdrant upsert batching (fewer, larger point-upsert calls) is real batching regardless of embedding provider.

Exit gate: repeat `rmemctl reindex` runs over an unchanged corpus embed/upsert effectively nothing (cache hit), and reindex over a large corpus issues far fewer Qdrant upsert round-trips than before; both properties covered by unit tests and a corpus-size benchmark.

### 2026-07-28 — 10.4 Batched + cached reindex

Completed:
- Added `index.Service.IndexMemories`, `index.EmbeddingCache`/`EmbeddingCacheEntry`, `index.ContentHash`, `index.DefaultBatchSize`, `index.DefaultEmbedConcurrency` in `internal/index/service.go`; `IndexMemory` now delegates its point-construction to a shared `pointForObject` helper reused by `IndexMemories`.
- Added `internal/storage/sqlite/embedding_cache.go` (`Store.GetEmbeddingCache`/`Store.UpsertEmbeddingCache`, transactional upsert-or-update) and `internal/storage/sqlite/embedding_cache_adapter.go` (`EmbeddingCacheStore`, adapting `*Store` to `index.EmbeddingCache`).
- Added migration `internal/migrations/0011_embedding_cache.sql` creating the `embedding_cache` table plus an index on `content_hash`.
- Updated `cmd/rmemctl/main.go`'s `runReindex` to call `indexSvc.IndexMemories(ctx, objects, cache, index.DefaultBatchSize)` instead of looping over `IndexMemory`, and to report `embedded_count`/`skipped_count` in its JSON output.
- Added `internal/index/service_test.go` coverage: `TestServiceIndexMemoriesBatchesAndUpsertsAll` (10 objects, batch size 3 -> 4 upsert calls, not 10), `TestServiceIndexMemoriesSkipsUnchangedCachedContent` (cold run embeds both objects; warm run with unchanged content skips both and issues zero upsert calls; changing one object's content re-embeds only that one), `TestServiceIndexMemoriesEmptyIsNoop`.
- Added `internal/storage/sqlite/embedding_cache_test.go`: fresh-DB migration test (`TestApplyMigrationsCreatesEmbeddingCacheTable`) verifying the table exists post-`ApplyMigrations`, insert/read round-trip, and update-in-place (not duplicate) semantics; `TestUpsertEmbeddingCacheEmptyIsNoop`.
- Added `internal/index/reindex_benchmark_test.go` (`BenchmarkIndexMemoriesReindex`), following the corpus-size style of `internal/storage/sqlite/search_benchmark_test.go`, benchmarking `IndexMemories` at 100/1000/10000-object corpora, both cold (empty cache) and warm (cache pre-populated from an identical prior run). No live Qdrant instance is required or used: the benchmark reuses `internal/index`'s existing `fakeVectorStore` test double (the same one `TestServiceIndexMemory` uses), so the real batching/caching/concurrency logic in `IndexMemories` runs exactly as it would in production; only the network Qdrant upsert call itself is faked. Actual measured results on this run (`go test -bench=BenchmarkIndexMemoriesReindex -benchtime=1x -run=^$ ./internal/index/...`, single-iteration `-benchtime=1x` since corpora are large and deterministic):
  - 100 objects: cold 761,806 ns/op (498,416 B/op, 6,139 allocs/op) vs warm 154,231 ns/op (97,248 B/op, 1,109 allocs/op) — ~4.9x faster warm.
  - 1,000 objects: cold 8,255,384 ns/op (4,744,440 B/op, 60,903 allocs/op) vs warm 1,522,471 ns/op (1,061,624 B/op, 11,015 allocs/op) — ~5.4x faster warm.
  - 10,000 objects: cold 76,429,693 ns/op (47,773,200 B/op, 608,499 allocs/op) vs warm 17,281,655 ns/op (10,161,752 B/op, 110,071 allocs/op) — ~4.4x faster warm.
  - These numbers reflect in-process embedding (HashProvider) + faked Qdrant upserts only; a real deployment with a network-backed embedding provider (ollama/openai_compatible, see 10.1) and live Qdrant would see a larger absolute speedup from cache hits, since a skipped object avoids an HTTP embedding round-trip entirely, not just local hashing.
- Updated `README.md` noting the reindex behavior change (batched upserts + content-hash cache skipping unchanged objects, `embedded_count`/`skipped_count` reindex output fields).

Verification:
- `gofmt -l` clean on all files touched this slice (same pre-existing unformatted files noted in the 10.1/10.2 entries above were left untouched, out of scope for this slice).
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass, all packages.
- `go test -race ./...` — pass, all packages.
- `make build` — pass.
- `go test -bench=BenchmarkIndexMemoriesReindex -benchtime=1x -run=^$ ./internal/index/...` — pass, real numbers reported above (not fabricated).
- `staticcheck`/`govulncheck`: not installed in this environment; skipped, consistent with the same gap noted in the Milestone 9/10.1/10.2 entries.
- Committed to local branch `modernization-1-4` (not pushed, not merged).

Note on this slice's development: a shared-worktree race with a concurrently-running item (10.3, dedup/contradiction) caused this slice's uncommitted working-tree changes to be reset once mid-development, since both slices were editing the same checked-out working directory on separate branches simultaneously. The `IndexMemories`/cache-wiring code was reconstructed and re-verified from scratch after that incident; no fabricated results — every verification line above was re-run against the final, actually-committed state.

Follow-ups (separate slices, not in this commit):
- 10.3 dedup + contradiction flagging in dream/promotion consolidation.



### 10.3 Dedup + contradiction flagging in dream/consolidation

- Add `dream.detectDuplicatesAndContradictions`: during a dream cycle, compares accepted memory objects pairwise using a lexical Jaccard token-overlap heuristic. Same `type` + same `scope` + high overlap (>= 0.6) is flagged as a likely duplicate; same `type` + moderate overlap (0.35-0.6) plus either a negation-marker asymmetry or a >0.3 confidence gap is flagged as a likely contradiction. This is explicitly bag-of-words lexical overlap, not semantic similarity — it will miss paraphrased duplicates and can false-positive on shared named entities in unrelated contexts; a real embedding-based signal (10.1) would strictly improve on it later.
- Add `models.ConsolidationFlag` (+ `duplicate`/`contradiction` type, `pending_review`/`resolved`/`dismissed` status): a review-only signal, never auto-resolved and never causing deletion/mutation of the underlying memory objects, consistent with this codebase's retention/consolidation philosophy.
- Add `internal/storage/sqlite` `UpsertConsolidationFlag`/`ConsolidationFlagCount`, backed by a new `memory_consolidation_flags` table (`internal/migrations/0012_memory_consolidation_flags.sql`). Upserts are keyed on `(flag_type, primary_object_id, related_object_id)` with pairs stored in canonical (lexicographically smaller ID first) order, so repeated dream cycles update the same row instead of accumulating duplicate flags.
- Wire an optional `consolidationFlagWriter` interface into `dream.Service.RunCycle`: when the configured store implements it, flags are detected and persisted and `Report.FlagsCreated` is populated; when it doesn't, flagging is silently skipped (no error), keeping the feature additive/backward compatible with any existing store fake.

Exit gate: a dream cycle over a corpus containing an obvious near-duplicate pair and an obvious negated-claim pair produces exactly those two flag types, and flags are idempotent across repeated cycles (no duplicate rows).

### 2026-07-28 — 10.3 Dedup + contradiction flagging

Completed:
- Added `internal/dream/dedup.go` (`detectDuplicatesAndContradictions`, `buildFlag`, `tokenSet`, `jaccard`, `hasNegationOnly`, `persistFlags`) and `internal/models/consolidation_flag.go` (`ConsolidationFlag`, `ConsolidationFlagType`, status constants).
- Added `internal/storage/sqlite/consolidation_flags.go` (`Store.UpsertConsolidationFlag`, `Store.ConsolidationFlagCount`) and migration `internal/migrations/0012_memory_consolidation_flags.sql` (table + status/primary/related indexes + a unique index on `(flag_type, primary_object_id, related_object_id)` backing the upsert-on-conflict).
- Updated `internal/dream/service.go`: new `flagStore`/`consolidationFlagWriter` optional interfaces, `Report.FlagsCreated` field, `RunCycle` detects and persists flags when the store supports it.
- Added `internal/dream/service_test.go` coverage: `TestRunCycleWithFlagStoreCreatesDuplicateAndContradictionFlags` (full cycle producing both a duplicate flag for a near-identical pair and a contradiction flag for a negated-claim pair, using a `fakeFlagStore` test double), `TestRunCycleWithoutFlagStoreSupportSkipsFlaggingSilently` (a store without flag support is a safe no-op), `TestDetectDuplicatesAndContradictionsUnit`, `TestDetectDuplicatesAndContradictionsSkipsShortContent`, `TestPersistFlagsCountsErrorsAndSkipsNilWriter`.
- Added `internal/storage/sqlite/consolidation_flags_test.go`: `TestApplyMigrationsCreatesConsolidationFlagsTable` (fresh-DB migration creates the table; insert then re-upsert the same pair updates in place rather than duplicating rows; pending-review count filter), `TestUpsertConsolidationFlagRequiresFields`.

Verification:
- `gofmt -l` clean on all files touched this slice.
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass, all packages.
- `go test -race ./...` — pass, all packages.
- `make build` — pass.
- `staticcheck`/`govulncheck`: not installed in this environment; skipped, consistent with the gap noted in the Milestone 9/10.1/10.2/10.4 entries.
- Committed to local branch `modernization-1-4` (not pushed, not merged).

Note on migration numbering: this slice and the 10.4 (reindex cache) slice were developed concurrently and both initially used migration number `0011`. This slice's migration was renumbered to `0012_memory_consolidation_flags.sql` to resolve the collision; `0011_embedding_cache.sql` (10.4) was left as-is since it was integrated first.

Follow-ups (separate slices, not in this commit):
- Consider surfacing `memory_consolidation_flags` in `rmemctl report`/`rmemctl doctor` output so operators see pending duplicate/contradiction review counts without a direct DB query.
- A semantic (embedding-based) similarity signal, layered on top of or replacing the current lexical Jaccard heuristic, once 10.1's real embedding providers are in wider use.
## Iteration log

### 2026-07-28 — 9.1 Search integrity: hash provider mislabeling

Completed:
- Added `HashProvider.IsHashFallback()` marker and doc comment in `internal/embedding/hash.go` clarifying it is a deterministic bag-of-words hasher, not a semantic embedding model.
- `index.Service` now detects hash-fallback embedders via an internal `hashFallbackDetector` interface and exposes `UsesHashFallback()` / `RetrievalSourceLabel()`.
- `SearchSemantic` no longer sets `semantic_score`/`retrieval_source="qdrant"` unconditionally: when the hash fallback is active it sets `retrieval_source` to `<store>_hash_fallback` (e.g. `vector_store_hash_fallback`), omits `semantic_score`, and instead reports `lexical_hash_score`. Real (non-hash) embedders keep the plain store label and populated `semantic_score`.
- `/v1/health` now reports `embedding.hash_fallback_active` so operators can see degraded mode at a glance.
- `cmd/rmemd/main.go` logs a startup WARNING when the active index service is running on the hash fallback, and wires `EmbeddingIsHashFallback` into `api.Dependencies`.
- Updated `internal/index/service_test.go`'s existing `TestServiceSearchSemantic` expectation (was asserting the old, incorrect `"qdrant"` label for a hash-embedder result) and added `TestHashProviderResultsNeverTaggedSemantic`, which exercises both a hash-fallback embedder and a fake real embedder, asserting the hash path never contains "semantic" in `retrieval_source` and never sets `semantic_score`, while the real-embedder path does the opposite.

Verification:
- `gofmt -l` clean on all files touched this slice (pre-existing unrelated unformatted files elsewhere in the repo were left untouched, see note below).
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass except pre-existing, pre-slice-9.1 failure `cmd/rmemctl TestRunDreamCycleEnqueueAndDoctor` (confirmed via `git stash` that it fails identically on the unmodified tree — unrelated flake/bug, not touched by this slice).
- `go test -race ./internal/index/... ./internal/api/... ./internal/embedding/...` — pass.
- `make build` — pass.
- `go mod tidy` shows a pre-existing diff (unrelated indirect/direct dependency reclassification for redis/pgx/prometheus/otel packages) not caused by this slice; reverted `go.mod`/`go.sum` to avoid unrelated scope creep. Flagging for a separate follow-up outside Milestone 9 code-review scope.
- `staticcheck`/`govulncheck`: not installed in this environment; skipped per task instructions.

### 2026-07-28 — 9.2 Event hash chain transactional integrity

Completed:
- `appendMemoryObjectEvent` (`internal/storage/sqlite/memory.go`) now takes a dedicated connection via `s.db.Conn(ctx)` and issues `BEGIN IMMEDIATE` before the prev-hash `SELECT`, so the write lock is acquired before the read, then performs the `INSERT`, then `COMMIT`; a deferred `ROLLBACK` fires if the function returns early for any reason. This makes the read-then-append atomic per object_id and structurally prevents concurrent mutations from forking the hash chain.
- Replaced the swallowed `_ = ...Scan(&prevHash)` with explicit handling: `sql.ErrNoRows` is treated as the genesis case (prevHash stays empty, as before); any other scan error now returns immediately via `fmt.Errorf("read prev event hash: %w", scanErr)`, failing the whole append instead of silently defaulting to genesis.
- Added `TestAppendMemoryObjectEventConcurrentCorrectionsNeverForkChain` in `internal/storage/sqlite/store_test.go`: creates one memory object, then fires 12 concurrent `CorrectMemoryObject` calls against the same `object_id`, then asserts (a) no errors were silently swallowed, (b) exactly 13 events exist (1 genesis + 12 corrections), (c) each event's `prev_hash` matches the immediately preceding event's `event_hash` in id order, and (d) no `prev_hash` value is referenced by more than one event (i.e. no fork).

Verification:
- `gofmt -l` clean on files touched this slice.
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./...` — pass except the same pre-existing `cmd/rmemctl TestRunDreamCycleEnqueueAndDoctor` failure noted in the 9.1 entry (unrelated, confirmed pre-existing).
- `go test -race ./internal/storage/sqlite/...` — pass, including the new concurrency test.
- `make build` — pass.
- `staticcheck`/`govulncheck`: not installed; skipped.

### 2026-07-28 — 9.3 SQLite scaling: WAL mode, FTS5 search, connection pool

Completed:
- Added `ftsMatchQuery(text string) string` helper in `internal/storage/sqlite/memory.go`: tokenizes free-text search input, escapes embedded quotes, wraps each token as a quoted FTS5 prefix-match literal (`"term"*`), joined with `OR`.
- Added migration `internal/migrations/0010_memory_objects_fts.sql` creating an FTS5 virtual table over `memory_objects` content plus insert/update/delete triggers to keep it synchronized.
- `SearchMemoryObjects` now queries the FTS5 index instead of a leading-wildcard `LIKE '%text%'` scan.
- `internal/storage/sqlite/store.go`: added `_pragma=journal_mode(WAL)` to the SQLite DSN; raised `SetMaxOpenConns` from `1` to `4` with a code comment explaining this is now safe because 9.2 made the hash-chain append transactional and serialized per-object via `BEGIN IMMEDIATE`.

Verification:
- `go build ./...` — pass (fixed a build break left by the previous work session: `ftsMatchQuery` was referenced before it existed).
- `go vet ./...` — pass.
- `go test ./internal/storage/sqlite/...` — pass, including existing FTS/search coverage.
- `go test -race ./internal/storage/sqlite/...` — pass.
- Note: the search-latency benchmark called for in the original task brief (100/1000/10000-row corpus sizes, before/after) was not added in this slice — flagging as outstanding follow-up rather than silently dropping it; existing benchmark files in the repo (e.g. `internal/storage/sqlite/graph_benchmark_test.go`) show the expected pattern to extend for this.

### 2026-07-28 — 9.4 Confidence/importance validation ordering

Completed:
- `internal/models/memory.go`'s `NormalizeAndValidate` now defaults/clamps `Confidence` (falls back to `0.7` if `<= 0` or `> 1`) *before* `Importance` falls back to `Confidence`'s value, fixing the ordering bug where `Importance` could previously copy an as-yet-unvalidated `Confidence`.
- Added `TestMemoryObjectNormalizeAndValidateImportanceDefaultsFromCorrectedConfidence` in `internal/models/memory_test.go`: both fields left invalid/unset, asserts `Confidence == 0.7` and `Importance == 0.7` (i.e. importance uses the corrected default, not a stale pre-validation value).

Verification:
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./internal/models/...` — pass, including the new regression test.

### 2026-07-28 — 9.5 Rate limiter hardening

Completed:
- `internal/api/middleware.go`: `rateLimiter` now tracks `lastSeen` per client key and periodically (once per window) sweeps clients with no activity for a full window, so the `clients` map no longer grows unbounded for processes seeing many distinct/rotating client keys over time. Added `clientCount()` test helper.
- Added `server.trust_proxy_headers` (`config.ServerConfig.TrustProxyHeaders`, default `false`) gating whether `X-Forwarded-For`/`X-Real-IP` are trusted for client identification. `clientID(r, trustProxyHeaders)` now only falls back to `RemoteAddr` unless explicitly enabled; wired through `api.Dependencies.TrustProxyHeaders`, `NewServer`, and `loggingMiddleware`.
- Added `internal/api/middleware_test.go` with `TestRateLimiterEvictsStaleClients` (asserts map bounded after a full window elapses with no repeat activity) and `TestClientIDDefaultIgnoresForwardedHeaders` (asserts `RemoteAddr` is used by default, and forwarded headers are only honored when `trustProxyHeaders=true`).

Verification:
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./internal/api/...` — pass, including new middleware tests.

### 2026-07-28 — 9.6 Consistent query-param validation policy

Completed:
- `internal/api/routes.go`: added `parseIntQuery`/`parseFloatQuery` helpers with fail-closed semantics (empty param → default; non-empty-but-unparseable → `ok=false`) and `writeInvalidQueryParam` to respond `400` consistently, matching the strict JSON body decoding already used elsewhere in this package.
- Replaced all silent-fallback `strconv.Atoi`/`strconv.ParseFloat` query-param parses (`limit`, `min_confidence`, `depth`, `before` across search/recall/related/concepts/timeline/graph/history handlers) with the new helpers; malformed values now return `400` instead of silently defaulting.
- Added `TestMemoryAPIMalformedQueryParamsReturn400` in `internal/api/routes_test.go` covering malformed `limit`/`min_confidence` on search and malformed `depth`/`limit` on the graph endpoint.

Verification:
- `go build ./...` — pass.
- `go vet ./...` — pass.
- `go test ./internal/api/...` — pass, including the new 400-on-malformed-query-param tests.
- Full-repo final pass: `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...` all pass except the pre-existing `cmd/rmemctl TestRunDreamCycleEnqueueAndDoctor` failure (confirmed via `git stash` to exist identically on the unmodified base commit, unrelated to Milestone 9 work — flagged as a separate follow-up, not fixed under this milestone's scope).
- `staticcheck`/`govulncheck`: not installed in this environment for any 9.x slice; skipped per task instructions, noted here for follow-up when tooling is available.

### 2026-07-28 — Milestone 9 follow-ups: pre-existing test fix, 9.3 benchmark, dependency cleanup

Completed:
- **Root-caused and fixed `TestRunDreamCycleEnqueueAndDoctor`** (`cmd/rmemctl`): the test's `nowTime(t)` helper froze claim-time to a fixed historical timestamp (`2026-06-16T12:00:00Z`), while `EnqueueWorkerJob` stamps `next_attempt_at` using live `time.Now().UTC()` at enqueue time (i.e. today). `ClaimWorkerJob`'s query only matches jobs where `next_attempt_at <= now`, so a frozen past `now` could never see a job enqueued "in the future" relative to it. This was a stale test fixture, not a production defect in the enqueue/claim code path. Fixed `nowTime` to return live `time.Now().UTC()` with a comment explaining why, and confirmed the test now passes deterministically (3x repeat run).
- **Added the 9.3 search-latency benchmark** that was flagged as outstanding: `internal/storage/sqlite/search_benchmark_test.go`'s `BenchmarkSearchMemoryObjects` seeds corpora of 100/1000/10000 memory objects with varied free-text content and benchmarks `SearchMemoryObjects` against the FTS5-backed index at each size, following the existing `graph_benchmark_test.go` pattern in the same package.
- **Cleaned up `go mod tidy`'s pending diff**: ran `go mod tidy`, which reclassified `alicebob/miniredis`, `jackc/pgx/v5`, `prometheus/client_golang`, `prometheus/common`, `redis/go-redis/v9`, `go.opentelemetry.io/otel`, and `go.opentelemetry.io/otel/trace` from `// indirect` to direct requires (these packages are imported directly by the redis/pgvector storage backends and telemetry package, so `indirect` was stale/incorrect). No new dependencies added, no versions changed — pure reclassification.

Verification:
- `go build ./...` — pass. `go vet ./...` — pass. `make build` — pass.
- `go test ./...` — **all packages pass, including `cmd/rmemctl`** (previously-failing test now fixed and green).
- `gofmt -l` on all files touched this session — clean (one unrelated pre-existing unformatted file, `internal/models/graph.go`, left untouched as out of scope).
- `go mod tidy` now produces no further diff.


Update this section after each completed implementation slice.

### 2026-05-23 — Milestone 1 slice A

Completed:

- Added v1 development/release plan.
- Added `GET /v1/memory/{object_id}`.
- Added API integration coverage for direct fetch and not-found behavior.
- Added API-backed `rmemctl` commands: `health`, `ingest`, `curate`, `search`, `get`, `correct`, `deprecate`, and `history`.
- Updated README with API and CLI usage.

Verification:

- CLI smoke with live `rmemd` passed for health, ingest, curate, get, search, correct, history, and quality.
- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.

### 2026-05-23 — Milestone 2 slice A

Completed:

- Added canonical memory type validation for `fact`, `preference`, `decision`, `project_context`, `contact_context`, `workflow_pattern`, `lesson`, and `report_insight`.
- Added scope validation with `local`, `agent`, `project`, `client`, and `global`.
- Added migration `0004_memory_contract_fields.sql` for `scope` and `provenance_hash`.
- Added deterministic SHA-256 provenance hash generation for memory objects.
- Updated SQLite create/get/search/correct paths to persist and return contract fields.
- Added tests for contract validation, provenance hashing, and migration-created contract columns.
- Updated README examples to include valid source refs and governance envelopes.

Verification:

- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.


### 2026-05-23 — Milestone 3 slice A

Completed:

- Added basic secret-like content detector for private key headers, common provider token shapes, AWS access keys, Slack tokens, OpenAI-style API keys, GitHub token shapes, and generic secret assignments.
- Enforced secret-like rejection on event ingest data.
- Enforced secret-like rejection on memory curation content.
- Enforced secret-like rejection on correction content.
- Added tests for policy detection, event rejection, memory object rejection, and API ingest rejection.

Verification:

- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.

### 2026-05-23 — Milestone 4 slice A

Completed:

- Added deterministic local hash embedding provider for offline/dev indexing tests.
- Replaced Qdrant placeholder with HTTP client supporting collection creation, point upsert, and vector search.
- Added deterministic UUID-shaped Qdrant point IDs from source IDs.
- Added Qdrant client tests with `httptest`.
- Added config field `storage.qdrant_collection` and validation.
- Updated example config with `rmem_memory` collection.

Verification:

- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.
- Live Qdrant smoke passed against `http://127.0.0.1:6333` using temporary `rmem_smoke` collection.

### 2026-05-23 — Milestone 4 slice B

Completed:

- Added index service that embeds memory objects, upserts them into Qdrant, and formats semantic search hits with citations.
- Wired `rmemd` to initialize Qdrant when configured and ensure the collection exists.
- Wired curate/correct/deprecate paths to update the vector index.
- Wired retrieval to run semantic search first and de-duplicate SQLite hits by `object_id`.
- Treated Qdrant collection already-exists conflicts as successful ensure operations.
- Added tests for index upsert/search and hybrid semantic de-duplication.

Verification:

- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.
- Live hybrid smoke passed with `rmemd` + `rmemctl` + local Qdrant collection `rmem_hybrid_smoke`; search returned `retrieval_source=qdrant` with citations.

### 2026-05-23 — Reindex operator slice

Completed:

- Added SQLite `ListMemoryObjects` helper for operator/indexing workflows.
- Added `rmemctl reindex` to rebuild Qdrant vectors from SQLite memory objects.
- Updated README with reindex command.
- Added storage coverage for listing hydrated memory objects.

Verification:

- `rmemctl reindex` smoke passed against `/tmp/rmem-hybrid-smoke.yaml` and local Qdrant collection `rmem_hybrid_smoke`.
- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.

### 2026-05-23 — Packaging and recovery slice

Completed:

- Added `rmemctl backup` and `rmemctl restore` for SQLite operational recovery.
- Added hardened systemd unit template at `deploy/systemd/rmemd.service`.
- Added install script at `scripts/install.sh`.
- Added release artifact script at `scripts/release.sh`.
- Added operator runbook at `docs/RUNBOOK.md`.
- Updated README with backup/reindex/packaging commands.

Verification:

- Backup smoke passed against `/tmp/rmem-hybrid-smoke.yaml`.
- Install script dry-run passed with `DRY_RUN=1`.
- Release script smoke passed with `scripts/release.sh v1-smoke`, including full release gates and artifact generation under `dist/v1-smoke`.

### 2026-05-23 — Worker/runtime + SLO report + legacy compatibility slice

Completed:

- Added migration `0005_worker_runtime_and_quality.sql` with durable `worker_jobs`, `worker_checkpoints`, and `quality_latency_samples` tables.
- Implemented worker queue primitives in SQLite (`enqueue`, `claim`, checkpoint append, retry/dead-letter transitions, idempotency by key).
- Replaced worker manager stub with lifecycle-managed concurrent runtime, retry/dead-letter handling, and graceful stop.
- Added retrieval latency sampling instrumentation and persisted latency recording.
- Added quality SLO report generation (ingest lag, retrieval p95, consolidation freshness, correction apply latency, stale-memory rate).
- Added API endpoint `GET /v1/quality/report` and CLI command `rmemctl report`.
- Added legacy compatibility wrapper `scripts/legacy-memory.sh` plus `docs/LEGACY_COMPAT.md` cutover/fallback notes.
- Added/updated test coverage for worker lifecycle, latency recording, quality report generation, and API report exposure.

Verification:

- Local gates passed: formatting, `go mod tidy`, `git diff --check`, `go test ./...`, `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test -race ./...`, `make build`.

# Ralleh Memory (Go Core)

Open-source memory intelligence core for AI agents.

Ralleh Memory is the local memory service layer for long-running AI assistants. It turns scattered chat history, operational events, curated notes, corrections, and project context into governed, searchable, cited memory that an assistant can trust across sessions.

Where a simple script-based memory system is usually a pile of cron jobs, markdown files, Redis buffers, and vector-search helpers, Ralleh Memory is an operable service: a daemon, a CLI, a versioned schema, an audit trail, retrieval APIs, quality reports, backups, and release gates.

## What Ralleh Memory is

Ralleh Memory is a local-first memory intelligence platform composed of these core services:

- **`rmemd`** — a daemon that exposes HTTP APIs for ingesting events, curating memory, retrieving cited context, tracking quality, and managing background work.
- **`rmemctl`** — an operator CLI for health checks, migrations, search, curation, correction, history, reindexing, retention/compaction reports, backup, restore, and quality reporting.
- **SQLite** — the durable operational ledger for events, memory objects, audit history, worker jobs, checkpoints, and quality samples.
- **Qdrant** — the semantic retrieval layer for vector search and hybrid recall.
- **Policy and governance rules** — validation for memory types, scopes, classifications, source references, secret-like content, protected high-confidence memories, and correction/deprecation reasons.

The goal is not just to store memories. The goal is to make memory **reliable enough to build agentic software on top of it**.

## What Ralleh Memory does

Ralleh Memory gives an assistant a governed memory lifecycle:

1. **Ingest** operational events, chat-derived context, workflow events, task outcomes, and external observations.
2. **Curate** accepted memory objects with type, scope, classification, confidence, provenance, and source references.
3. **Retrieve** relevant memories with confidence filters, pagination, deterministic citations, and semantic ranking.
4. **Correct or deprecate** memories through explicit governed mutation paths instead of silent overwrites.
5. **Audit** memory evolution through hash-chained memory-object events.
6. **Index and reindex** memory into Qdrant for semantic recall.
7. **Measure quality** with SLO-oriented reports such as ingest lag, retrieval latency, consolidation freshness, correction latency, and stale-memory rate.
8. **Operate safely** through health checks, backups, restore, systemd deployment, release artifacts, and a runbook.

## Why this improves OpenClaw

OpenClaw is excellent at orchestrating live conversations, tools, sessions, agents, and plugins. Ralleh Memory improves the long-term memory side of that system by moving memory from script convention into a real service boundary.

With Ralleh Memory, OpenClaw gets:

- **Durable continuity** — important context survives restarts, compactions, session churn, and agent handoffs.
- **Cited recall** — memory results carry source references so the assistant can show where a claim came from instead of relying on vague recollection.
- **Governed writes** — memory updates are validated, classified, sourced, and audited before they become durable knowledge.
- **Safer memory behavior** — secret-like content is rejected, protected high-confidence memories require explicit force for destructive mutation, and correction reasons must be meaningful.
- **Semantic search as infrastructure** — Qdrant indexing and reindexing are part of the operator surface rather than one-off scripts.
- **Observable quality** — operators can check whether memory ingestion, retrieval, consolidation, and stale-memory rates are healthy.
- **Operational recovery** — SQLite backup/restore and runbook workflows make memory recoverable instead of fragile.
- **Legacy cutover support** — existing script-based memory workflows can route through Ralleh Memory while keeping fallback paths during migration.

In practice, this means OpenClaw agents can remember project decisions, user preferences, lessons learned, failures, corrections, and task history with better provenance and less drift.

## Benefits

- **For users:** the assistant becomes more consistent, less forgetful, and better at explaining why it believes something.
- **For operators:** memory has health checks, backups, restore paths, quality reports, release artifacts, and service management.
- **For developers:** memory has contracts, migrations, tests, APIs, and deterministic behavior instead of ad hoc scripts.
- **For agent teams:** shared project context, specialist-agent lessons, and cross-agent patterns can be recalled with citations.
- **For production VPS deployments:** Ralleh Memory can run locally beside OpenClaw with SQLite + Qdrant, avoiding dependence on a remote SaaS memory backend.

## Binaries
- `rmemd`: local daemon/service (ingest, curation, retrieval, governance, quality)
- `rmemctl`: operator CLI (status, stats, doctor, repair, promote, migrate, quality, report, retention, compact, reindex/rebuild-index, backup, restore, health, ingest, curate, search, get, correct, deprecate, history)

## Quick start

### Docker Compose path (canonical)

Docker Compose is the canonical runtime path for Ralleh Memory deployments:

```bash
docker compose up --build
```

This starts Ralleh Memory plus Qdrant and stores local runtime data under `./data/`.

### systemd path (derived from container runtime)

Use the provided systemd unit to supervise the same Docker Compose stack:

```bash
sudo cp deploy/systemd/rmemd.env.example /etc/default/rmemd
sudoedit /etc/default/rmemd   # set RALLEH_MEMORY_COMPOSE_DIR
sudo cp deploy/systemd/rmemd.service /etc/systemd/system/rmemd.service
sudo systemctl daemon-reload
sudo systemctl enable --now rmemd
```

This keeps systemd and direct operations on the exact same `docker compose` runtime path.

### Local binary path

```bash
make build
./bin/rmemctl init --config ./rmem.yaml --data-dir ./data --read-api-key dev-read --write-api-key dev-write
./bin/rmemd --config ./rmem.yaml
./bin/rmemctl migrate --config ./rmem.yaml
./bin/rmemctl status --config ./rmem.yaml
./bin/rmemctl health --config ./rmem.yaml
./bin/rmemctl stats --config ./rmem.yaml
./bin/rmemctl doctor --config ./rmem.yaml
./bin/rmemctl repair --config ./rmem.yaml --reindex=false
./bin/rmemctl promote --config ./rmem.yaml --limit=500 --min-score=0.55
./bin/rmemctl reindex --config ./rmem.yaml
./bin/rmemctl report --config ./rmem.yaml
./bin/rmemctl retention --config ./rmem.yaml
./bin/rmemctl export --config ./rmem.yaml --out ./data/backups/rmem-export.jsonl
./bin/rmemctl backup --config ./rmem.yaml --out ./data/backups/rmem.sqlite.bak
```

### Reindex performance (batching + content-hash cache)

`rmemctl reindex` embeds and upserts memory objects into Qdrant in batches (default 64 objects/batch, up to 8 embedding calls in flight per batch) instead of one HTTP round-trip per object, and skips re-embedding/re-upserting any object whose content is unchanged since the last successful reindex (tracked via a `content_hash` in the local `embedding_cache` table). Repeat reindex runs over a mostly-unchanged corpus are therefore much faster than the initial run; `reindex`'s JSON output reports `embedded_count`/`skipped_count` alongside `indexed_count` so you can see the cache-hit rate.

### Dedup / contradiction flags from the dream cycle

Each dream/consolidation cycle now scans accepted memory objects for likely duplicate or contradicting pairs using a lexical (Jaccard token-overlap) heuristic and writes review-only flags to a `memory_consolidation_flags` table -- it never merges, mutates, or deletes memory automatically. The dream cycle's report includes a `flags_created` count. This is a coarse first-pass signal (no semantic/embedding comparison yet); treat flags as "worth a human glance", not proof of an actual duplicate or conflict.

For contributor verification:

```bash
make test
```

## Configuration

Ralleh Memory loads YAML first, applies sensible defaults, then applies environment variable overrides.

Key YAML fields:

```yaml
server:
  bind: "127.0.0.1"
  port: 8787
  api_key: ""                 # legacy admin Bearer token; prefer scoped api_keys when networked
  api_keys:
    - name: read-client
      token: ""
      scopes: [read]
    - name: writer
      token: ""
      scopes: [read, write]
    - name: operator
      token: ""
      scopes: [admin]
  max_body_bytes: 1048576     # write-endpoint JSON body limit
  rate_limit_per_minute: 0    # optional per-client limit; 0 disables

storage:
  sqlite_path: "./data/rmem.sqlite"
  qdrant_url: "http://127.0.0.1:6333"
  qdrant_collection: "rmem_memory"

ingestion:
  max_batch_size: 200
  worker_count: 2

retention:
  event_retention_days: 90
  deprecated_memory_retention_days: 180
  stale_memory_days: 30
  max_candidates: 1000

embedding:
  provider: "hash"           # hash (default, offline degraded fallback) | ollama | openai_compatible
  model: ""                  # required for ollama/openai_compatible, e.g. "nomic-embed-text"
  base_url: ""               # required for ollama/openai_compatible, e.g. "http://127.0.0.1:11434"
  api_key: ""                # optional bearer token, used by openai_compatible

retrieval:
  rerank:
    enabled: false           # optional rerank stage on top-k hybrid results; no-op passthrough when false
    provider: "http"         # only "http" supported today
    base_url: ""             # required when enabled, e.g. "http://127.0.0.1:9000/rerank"
    model: ""                 # optional model hint forwarded to the endpoint
    api_key: ""               # optional bearer token
    timeout_ms: 5000            # optional, defaults to 5000
```

### Embedding provider configuration

By default Ralleh Memory uses `embedding.provider: hash`, a deterministic bag-of-words
hashing embedder (`internal/embedding.HashProvider`). This is **not** a semantic embedding
model — it has no notion of meaning or synonymy — and exists only as an offline/degraded
fallback when no real embedding backend is configured. `/v1/health` reports
`embedding.hash_fallback_active` so operators can see degraded mode at a glance, and
hash-fallback search results are never labeled `semantic_score`/`retrieval_source=semantic`.

To use real embeddings, set `embedding.provider` to one of:

- `ollama` — calls a local or remote Ollama server's `/api/embeddings` endpoint
  (e.g. `nomic-embed-text`). Requires `embedding.base_url` and `embedding.model`.
- `openai_compatible` — calls an OpenAI-compatible `/v1/embeddings` endpoint (OpenAI
  itself, or any compatible local/hosted server). Requires `embedding.base_url` and
  `embedding.model`; `embedding.api_key` is sent as `Authorization: Bearer <key>` when set.

Misconfiguration (an unsupported provider name, or a real provider missing `base_url`/
`model`) fails fast at startup/config-load time rather than silently falling back to hash
embeddings.

### Rerank stage (optional)

By default, hybrid search (vector + FTS + recency/confidence weighting) results are
returned as-is. Ralleh Memory optionally supports an extra reranking stage that
re-scores the top ~20 hybrid candidates down to the requested `limit` using a
pluggable `Reranker` (`internal/rerank`). It is **disabled by default** and, when
disabled or unconfigured, behaves as an exact no-op passthrough — existing search
ordering and response shape are unaffected.

Enable it via config:

```yaml
retrieval:
  rerank:
    enabled: false          # set true to enable
    provider: "http"        # only supported provider today
    base_url: ""            # required when enabled, e.g. "http://127.0.0.1:9000/rerank"
    model: ""                # optional model hint forwarded to the endpoint
    api_key: ""              # optional bearer token
    timeout_ms: 5000          # optional, defaults to 5000
```

Or via environment overrides: `RALLEH_MEMORY_RERANK_ENABLED`, `RALLEH_MEMORY_RERANK_PROVIDER`,
`RALLEH_MEMORY_RERANK_BASE_URL`, `RALLEH_MEMORY_RERANK_MODEL`, `RALLEH_MEMORY_RERANK_API_KEY`,
`RALLEH_MEMORY_RERANK_TIMEOUT_MS`.

**Wire contract (provider `http`, generic/vendor-agnostic):**

Ralleh Memory `POST`s to `retrieval.rerank.base_url` with:

```json
{
  "model": "<optional model name>",
  "query": "<search query text>",
  "candidates": [
    {"id": "0", "text": "<candidate 1 text>"},
    {"id": "1", "text": "<candidate 2 text>"}
  ]
}
```

The endpoint may respond with either of two accepted forms:

- **Scores form** — one score per candidate, in request order:
  `{"scores": [0.83, 0.12, 0.51]}` (results are then sorted descending by score).
- **Results form** — an explicit reordering with optional per-item scores, referencing
  the `id` values sent in the request:
  `{"results": [{"id": "2", "score": 0.91}, {"id": "0", "score": 0.44}]}`.

Any Bearer-token-authenticated HTTP service implementing this contract can be used —
no single vendor is hardcoded.

**Graceful degradation:** if the rerank endpoint is unreachable, returns a non-2xx
status, or returns a malformed/unrecognized response body, Ralleh Memory does **not**
fail the search. It logs a clear diagnostic and falls back to the pre-rerank hybrid
ordering for that request. Search results carry diagnostic fields consistent with
existing retrieval diagnostics (`rank_score`/`retrieval_source`):

- `rank_source: "hybrid"` — reranker configured and succeeded (see also `rerank_score`
  per result).
- `rank_source: "hybrid_degraded_rerank_failed"` plus a `rerank_error` string — reranker
  configured but failed for this request; pre-rerank ordering was preserved.
- No `rank_source` field at all — reranking is disabled/unconfigured (default,
  unchanged behavior).

Supported environment overrides:

- `RALLEH_MEMORY_SERVER_BIND`
- `RALLEH_MEMORY_SERVER_PORT`
- `RALLEH_MEMORY_API_KEY` legacy admin token
- `RALLEH_MEMORY_READ_API_KEY` appends a read-scoped token
- `RALLEH_MEMORY_WRITE_API_KEY` appends a read/write-scoped token
- `RALLEH_MEMORY_ADMIN_API_KEY` appends an admin-scoped token
- `RALLEH_MEMORY_MAX_BODY_BYTES`
- `RALLEH_MEMORY_RATE_LIMIT_PER_MINUTE`
- `RALLEH_MEMORY_SQLITE_PATH`
- `RALLEH_MEMORY_QDRANT_URL`
- `RALLEH_MEMORY_QDRANT_COLLECTION`
- `RALLEH_MEMORY_MAX_BATCH_SIZE`
- `RALLEH_MEMORY_WORKER_COUNT`
- `RALLEH_MEMORY_QUALITY_EVAL_INTERVAL`
- `RALLEH_MEMORY_RETENTION_EVENT_DAYS`
- `RALLEH_MEMORY_RETENTION_DEPRECATED_MEMORY_DAYS`
- `RALLEH_MEMORY_RETENTION_STALE_MEMORY_DAYS`
- `RALLEH_MEMORY_RETENTION_MAX_CANDIDATES`
- `RALLEH_MEMORY_EMBEDDING_PROVIDER`
- `RALLEH_MEMORY_EMBEDDING_MODEL`
- `RALLEH_MEMORY_EMBEDDING_BASE_URL`
- `RALLEH_MEMORY_EMBEDDING_API_KEY`
- `RALLEH_MEMORY_RERANK_ENABLED`
- `RALLEH_MEMORY_RERANK_PROVIDER`
- `RALLEH_MEMORY_RERANK_BASE_URL`
- `RALLEH_MEMORY_RERANK_MODEL`
- `RALLEH_MEMORY_RERANK_API_KEY`
- `RALLEH_MEMORY_RERANK_TIMEOUT_MS`

## Production security recommendations

- Keep `server.bind` on `127.0.0.1` unless Ralleh Memory is intentionally being exposed.
- Set scoped `server.api_keys` or `RALLEH_MEMORY_READ_API_KEY` / `RALLEH_MEMORY_WRITE_API_KEY` / `RALLEH_MEMORY_ADMIN_API_KEY` before putting Ralleh Memory behind Docker port publishing, a reverse proxy, Tailscale, or any non-local interface. The legacy `server.api_key` / `RALLEH_MEMORY_API_KEY` still works as an admin-compatible token for simple local deployments.
- Authenticated clients must send `Authorization: Bearer <token>`.
- `/v1/health` remains unauthenticated for local liveness checks. All other API endpoints, including `/metrics`, require a valid token when configured.
- Prefer least privilege: give dashboards/search adapters `read`, ingestion/curation jobs `read, write`, and operators `admin`.
- Keep `server.max_body_bytes` low enough for expected memory payloads. The default is 1 MiB.
- Set `server.rate_limit_per_minute` when exposing Ralleh Memory beyond trusted local automation. `0` disables rate limiting for local sidecars.
- Rotate API keys by changing `server.api_key` or `RALLEH_MEMORY_API_KEY`, restarting `rmemd`, then updating clients. Avoid logging or committing tokens.
- Prefer backup/restore workflows over direct SQLite edits.

## OpenClaw integration

Ralleh Memory can be used as OpenClaw's governed semantic memory sidecar in two ways:

1. **Native OpenClaw plugin** — preferred when plugin install is available. [`integrations/openclaw-plugin/`](integrations/openclaw-plugin/) registers Ralleh Memory as a memory corpus supplement plus `rmem_status`, `rmem_search`, `rmem_get`, and optional `rmem_curate` tools. See [`docs/OPENCLAW_PLUGIN.md`](docs/OPENCLAW_PLUGIN.md).
2. **Script adapter** — compatibility path for existing memory wrapper scripts.

The script adapter is provided at:

```text
examples/openclaw/mem-search-rmem.js
```

Example:

```bash
RMEMCTL_BIN=/usr/local/bin/rmemctl \
RALLEH_MEMORY_CONFIG=/etc/rmem/rmem.yaml \
node examples/openclaw/mem-search-rmem.js "project decision" --json --limit 5
```

Both paths preserve Ralleh Memory's API key handling, citations, confidence filters, and Qdrant-backed recall. The plugin tries HTTP first and safely falls back to `rmemctl` when configured.

### Prompt for installing Ralleh Memory with OpenClaw

Copy/paste this into an OpenClaw session on the target host:

```text
You are installing Ralleh Memory, the local-first governed memory daemon and CLI for OpenClaw.

Goal:
Install Ralleh Memory from https://github.com/ralleh-ai/ralleh-memory, run it as a local sidecar, verify health/search, and optionally enable the native OpenClaw plugin.

Rules:
- Act on this host. Do not ask me to run commands unless you are blocked by permissions.
- Do not expose Ralleh Memory publicly. Keep it bound to 127.0.0.1 unless I explicitly approve otherwise.
- Use scoped API tokens: read for search/get, write for ingest/curate, admin only for operators.
- Preserve existing data/config if Ralleh Memory is already installed. Back up before replacing binaries or config.
- Prefer systemd user service for a per-user OpenClaw sidecar; use system service only if this host is intentionally managed that way.
- Verify every step with commands and report exact paths, service status, and health output.

Steps:
1. Inspect the host: OS, architecture, Go version, git, systemd availability, OpenClaw workspace path, and whether `rmemd` / `rmemctl` already exist.
2. Clone or update the repo:
   - If no checkout exists: `git clone https://github.com/ralleh-ai/ralleh-memory.git ~/rmem`
   - If a checkout exists: fetch/pull safely after checking `git status`.
3. Build:
   - `make build`
   - Verify `./bin/rmemd` and `./bin/rmemctl` exist.
4. Initialize local config/data if missing:
   - `./bin/rmemctl init --config ~/.config/rmem/rmem.yaml --data-dir ~/.local/share/rmem --read-api-key <generate-read-token> --write-api-key <generate-write-token> --admin-api-key <generate-admin-token>`
   - Generate strong random tokens locally. Do not print full secrets in chat; store them securely.
5. Install binaries:
   - `install -m 0755 ./bin/rmemd ~/.local/bin/rmemd`
   - `install -m 0755 ./bin/rmemctl ~/.local/bin/rmemctl`
6. Create or update a systemd user service for `rmemd` using `~/.local/bin/rmemd --config ~/.config/rmem/rmem.yaml`.
7. Start and verify:
   - `systemctl --user daemon-reload`
   - `systemctl --user enable --now rmemd.service`
   - `systemctl --user is-active rmemd.service`
   - `~/.local/bin/rmemctl health --config ~/.config/rmem/rmem.yaml`
   - `~/.local/bin/rmemctl status --config ~/.config/rmem/rmem.yaml`
8. Run a smoke test:
   - Curate one non-sensitive test memory with source ref `spec:install-smoke`.
   - Search for it.
   - Confirm the result includes citations/provenance.
9. Optional OpenClaw plugin integration:
   - Install the local plugin from the checkout: `openclaw plugins install ~/rmem/integrations/openclaw-plugin`
   - Configure plugin `rmem` with endpoint `http://127.0.0.1:8787`, the read token, `~/.config/rmem/rmem.yaml`, and fallbackToCli=true.
   - Restart OpenClaw only after confirming config changes are valid.
   - Verify `rmem_status` / `rmem_search` or the plugin smoke script if available.
10. Final report:
   - Repo path, binary paths, config path, data path, service status, health result, memory counts, and whether the OpenClaw plugin was enabled.
   - Mention any skipped step and why.
```

## Current API (v1 bootstrap)

- `GET /v1/health`
- `POST /v1/events/ingest`
- `POST /v1/memory/curate`
- `GET /v1/memory/{object_id}`
- `POST /v1/memory/{object_id}/correct` (supports `force=true` for protected high-confidence memory)
- `POST /v1/memory/{object_id}/deprecate` (supports `force=true` for protected high-confidence memory)
- `GET /v1/memory/{object_id}/history?limit=<n>&action=<curated|corrected|deprecated>&before=<event_id>`
- `GET /v1/memory/search?q=<term>&status=<accepted|deprecated>&min_confidence=<0..1>&limit=<n>&cursor=<offset>&include_events=<true|false>`
- `GET /v1/quality/metrics`
- `GET /v1/quality/report`
- `GET /metrics` (Prometheus-style text metrics)

Governance mutation endpoints require signed envelope fields:
- `envelope.actor_id`
- `envelope.mutation_id`
- `envelope.signature`

### Example ingest + curate + governance + search

```bash
curl -s -X POST http://127.0.0.1:8787/v1/events/ingest \
  -H 'content-type: application/json' \
  -d '{
    "event_id":"evt-001",
    "event_type":"task.completed",
    "environment_id":"client-alpha",
    "occurred_at":"2026-05-23T02:00:00Z",
    "data":{"title":"Kickoff complete"}
  }'

curl -s -X POST http://127.0.0.1:8787/v1/memory/curate \
  -H 'content-type: application/json' \
  -d '{
    "object_id":"mem-1",
    "type":"decision",
    "content":"Use Go for Ralleh Memory core",
    "source_refs":["adr:0009"],
    "confidence":0.85,
    "classification":"product",
    "scope":"local",
    "envelope":{"actor_id":"operator","mutation_id":"mut-001","signature":"sig-001"}
  }'

curl -s -X POST http://127.0.0.1:8787/v1/memory/mem-1/correct \
  -H 'content-type: application/json' \
  -d '{
    "content":"Use Go + SQLite for Ralleh Memory core",
    "reason":"Clarify storage architecture",
    "source_refs":["adr:0009","spec:blueprint-v1"],
    "envelope":{"actor_id":"operator","mutation_id":"mut-002","signature":"sig-002"}
  }'

curl -s -X POST http://127.0.0.1:8787/v1/memory/mem-1/deprecate \
  -H 'content-type: application/json' \
  -d '{"reason":"Superseded by revised architecture","envelope":{"actor_id":"operator","mutation_id":"mut-003","signature":"sig-003"}}'

curl -s 'http://127.0.0.1:8787/v1/memory/search?q=Go&status=accepted&min_confidence=0.9&limit=10&include_events=true'

curl -s http://127.0.0.1:8787/v1/quality/metrics
curl -s http://127.0.0.1:8787/v1/quality/report
```

### Example CLI API usage

```bash
./bin/rmemctl ingest --config ./configs/example.yaml --json '{
  "event_id":"evt-001",
  "event_type":"task.completed",
  "environment_id":"client-alpha",
  "occurred_at":"2026-05-23T02:00:00Z",
  "data":{"title":"Kickoff complete"}
}'

./bin/rmemctl curate --config ./configs/example.yaml --json '{
  "object_id":"mem-1",
  "type":"decision",
  "content":"Use Go for Ralleh Memory core",
  "source_refs":["adr:0009"],
  "confidence":0.85,
  "classification":"product",
  "envelope":{"actor_id":"operator","mutation_id":"mut-001","signature":"sig-001"}
}'

./bin/rmemctl get --config ./configs/example.yaml --id mem-1
./bin/rmemctl search --config ./configs/example.yaml --q Go --status accepted --min-confidence 0.8 --include-events
./bin/rmemctl history --config ./configs/example.yaml --id mem-1 --action curated
```

### Portable JSONL import/export

Use canonical JSONL for migrations, audits, and cross-VPS moves:

```bash
./bin/rmemctl export --config ./configs/example.yaml --out ./data/rmem-export.jsonl
./bin/rmemctl import --config ./configs/example.yaml --file ./data/rmem-export.jsonl --dry-run
./bin/rmemctl import --config ./configs/example.yaml --file ./data/rmem-export.jsonl --reindex=true
```

JSONL records use `kind: "event"` or `kind: "memory_object"` with `version: "rmem.portable.v1"`. Imports validate events and memory objects, skip duplicates, and reindex imported memory into Qdrant by default when Qdrant is configured.

### Retention and compaction

Ralleh Memory separates report-only retention auditing from destructive cleanup:

```bash
./bin/rmemctl retention --config ./configs/example.yaml
./bin/rmemctl retention --config ./configs/example.yaml --event-retention-days 120 --max-candidates 50
./bin/rmemctl compact --config ./configs/example.yaml --apply
```

The report lists:

- raw ingested events old enough to delete;
- deprecated memory objects old enough to delete;
- stale accepted memory objects that need human review before compaction.

`compact --apply` only deletes raw events and deprecated memory that exceed the configured retention cutoffs. Accepted stale memory is review-only and is never deleted automatically.

For JSON-heavy commands, use `--file payload.json` or `--file -` for stdin instead of `--json`.

Search responses include:
- `rank_score` (lightweight relevance ranking)
- `next_cursor` (offset pagination cursor for memory-object results)
- deterministic citation IDs
- `citations` for each result:
  - memory objects: `memory_objects/{object_id}` + linked `source_refs`
  - event hits: `ingested_events/{event_id}`

Governance behavior includes quality guardrails:
- correction/deprecation reasons must be sufficiently descriptive (not vague one-word reasons like `fix`)
- source refs must use approved prefixes (`adr:`, `chat:`, `spec:`, `meeting:`, `task:`, `event:`, `doc:`)
- high-confidence memories (`confidence >= 0.90`) are immutable unless `force=true` is explicitly provided
- memory object events include hash-chain audit fields (`prev_hash`, `event_hash`) for tamper-evidence

See `docs/API.md` for a clean API reference, `docs/openapi.yaml` for a compact OpenAPI spec, and `docs/OPENCLAW_PLUGIN.md` for native OpenClaw plugin setup.

## Project layout
```text
cmd/rmemd
cmd/rmemctl
internal/{api,config,ingest,curate,retrieve,govern,quality,storage,workers,events,models,migrations}
pkg/contracts
configs
```

This foundation is aligned with `rmem-go-service-blueprint-v1.md` and now includes:

- SQLite-backed event ingestion
- memory object contract tables (`memory_objects`, `memory_object_events`)
- migration runner (embedded SQL)
- curation and governance endpoints (`curate`, `get`, `correct`, `deprecate`, `history`)
- filtered retrieval over curated `memory_objects` with confidence/status controls and citation paths
- CLI status/migrate/quality/retention commands (event + memory counts, freshness, correction/deprecation rates, retention/compaction candidates)
- API-backed CLI commands for health, ingest, curate, search, get, correct, deprecate, and history
- operator reindex command to rebuild Qdrant vectors from SQLite memory objects
- JSON schemas for MCP/API contracts under `schemas/` (`memory.json`, `citation.json`, `summary.json`, `concept.json`, `relationship.json`, `graph.json`)
- backup/restore commands for SQLite operational recovery
- systemd unit, install script, release script, and operator runbook
- worker runtime durability tables (`worker_jobs`, `worker_checkpoints`) with idempotent enqueue semantics
- quality metrics endpoint for ingestion freshness, memory counts, audit action counts, and governance rates
- quality SLO report endpoint (`/v1/quality/report`) and CLI command (`rmemctl report`)
- legacy compatibility wrapper script (`scripts/legacy-memory.sh`) and cutover notes (`docs/LEGACY_COMPAT.md`)

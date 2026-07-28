# Ralleh Memory API Reference

Base URL defaults to `http://127.0.0.1:8787`.

## Authentication

`GET /v1/health` is intentionally unauthenticated for local liveness checks.

All other endpoints require this header when `server.api_key`, `server.api_keys`, or token env vars are configured:

```http
Authorization: Bearer <token>
```

Token scopes:

- `read`: `/metrics`, quality endpoints, search, get, and history.
- `write`: ingest, curate, correct, and deprecate. Write clients commonly also receive `read`.
- `admin`: all endpoints.

The legacy `server.api_key` / `RALLEH_MEMORY_API_KEY` behaves as an admin-compatible token for backward compatibility.

Unauthorized responses are JSON:

```json
{"error":"unauthorized","message":"missing or invalid bearer token for required scope: read"}
```

## Endpoints

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/v1/health` | Liveness and SQLite health. |
| `POST` | `/v1/events/ingest` | Ingest an operational event. |
| `POST` | `/v1/memory/curate` | Create an accepted memory object. |
| `GET` | `/v1/memory/{object_id}` | Fetch one memory object. |
| `POST` | `/v1/memory/{object_id}/correct` | Correct a memory object with audit history. |
| `POST` | `/v1/memory/{object_id}/deprecate` | Deprecate a memory object. |
| `GET` | `/v1/memory/{object_id}/history` | Return memory audit events. |
| `GET` | `/v1/memory/search` | Search curated memory and optionally raw ingested events. |
| `GET` | `/v1/quality/metrics` | JSON quality snapshot. |
| `GET` | `/v1/quality/report` | JSON SLO-oriented quality report. |
| `GET` | `/metrics` | Prometheus-style text metrics. |

## Write limits

JSON write endpoints are limited by `server.max_body_bytes` / `RALLEH_MEMORY_MAX_BODY_BYTES`.
Oversized bodies return:

```json
{"error":"request body too large"}
```

## Search query parameters

`GET /v1/memory/search`

| Parameter | Description |
|---|---|
| `q` | Search text. |
| `status` | Optional memory status filter, e.g. `accepted` or `deprecated`. |
| `min_confidence` | Minimum memory confidence from `0` to `1`. |
| `limit` | Result limit. |
| `cursor` | Offset cursor returned by prior search. |
| `include_events` | Include raw ingested event hits when `true`. |

Search results include deterministic `citations`, `rank_score`, and `retrieval_source`.

## Memory write request

`POST /v1/memory/curate`

```json
{
  "object_id": "mem-1",
  "type": "decision",
  "content": "Use Ralleh Memory for governed long-term memory.",
  "source_refs": ["adr:0001"],
  "confidence": 0.85,
  "classification": "product",
  "scope": "local",
  "envelope": {
    "actor_id": "operator",
    "mutation_id": "mut-001",
    "signature": "sig-001"
  }
}
```

Allowed source ref prefixes are `adr:`, `chat:`, `spec:`, `meeting:`, `task:`, `event:`, and `doc:`.

## Retention and compaction

`rmemctl retention` produces a report-only audit of retention candidates:

```bash
rmemctl retention --config ./configs/example.yaml
rmemctl retention --config ./configs/example.yaml --event-retention-days 120 --deprecated-memory-retention-days 365 --stale-memory-days 45 --max-candidates 100
```

`rmemctl compact --apply` performs safe cleanup:

```bash
rmemctl compact --config ./configs/example.yaml --apply
```

Cleanup deletes only:

- raw ingested events older than `retention.event_retention_days`;
- deprecated memory objects older than `retention.deprecated_memory_retention_days`.

Accepted stale memory older than `retention.stale_memory_days` is reported for review but never deleted automatically.

Environment overrides:

- `RALLEH_MEMORY_RETENTION_EVENT_DAYS`
- `RALLEH_MEMORY_RETENTION_DEPRECATED_MEMORY_DAYS`
- `RALLEH_MEMORY_RETENTION_STALE_MEMORY_DAYS`
- `RALLEH_MEMORY_RETENTION_MAX_CANDIDATES`

## Portable JSONL

`rmemctl export` and `rmemctl import` use newline-delimited JSON records for migrations and audits.

Event record:

```json
{"kind":"event","version":"rmem.portable.v1","event":{"event_id":"evt-1","event_type":"task.completed","environment_id":"local","occurred_at":"2026-05-23T19:45:00Z","data":{"ok":true}}}
```

Memory record:

```json
{"kind":"memory_object","version":"rmem.portable.v1","memory":{"object_id":"mem-1","type":"decision","schema_version":"v1","content":"Use Ralleh Memory.","source_refs":["spec:portable-jsonl"],"confidence":0.8,"classification":"operations","scope":"local","status":"accepted"}}
```

Imports validate records, skip duplicates, and can reindex imported memory into Qdrant.

## OpenAPI

A compact OpenAPI document is provided at `docs/openapi.yaml`.

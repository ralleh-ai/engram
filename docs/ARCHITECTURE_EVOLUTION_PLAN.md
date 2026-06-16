# Ralleh Memory Architecture Evolution Plan (Agent-Native)

Status: draft (maintainer execution brief)

## Goal
Evolve ENGRAM/Ralleh Memory from a strong local-first memory core into a production-grade, multi-agent memory substrate for OpenClaw, Ralleh Flow, and future MCP services.

## Current baseline (already strong)
- Solid Go boundaries (`cmd/`, `internal/`, `pkg/contracts/`)
- Governed memory lifecycle (curate/correct/deprecate + audit trail)
- Retrieval APIs + semantic index integration (Qdrant)
- Migrations + operator CLI + packaging/release support

## Source-of-truth direction
Short term (v1.1):
- Keep SQLite + Qdrant as default local-first deployment.
- Add explicit storage interface boundaries so backends can be swapped safely.

Medium term (v1.2+):
- Add Redis for working memory/session queues.
- Add Postgres (+ pgvector) for durable long-term multi-instance memory.
- Keep SQLite path as single-node mode.

## High-priority architecture moves
1. **Memory subsystem boundaries**
   - Introduce explicit package ownership for `promotion`, `recall`, `graph`, and `telemetry`.
2. **Canonical memory types**
   - Extend type taxonomy to include: `conversation`, `procedure`, `artifact`, `goal`, `correction`, `summary`, `relationship`, `concept`.
3. **Promotion pipeline**
   - Capture events -> score -> promote -> consolidate; prevent direct long-term writes for noisy inputs.
4. **Recall engine API**
   - Add first-class methods/handlers for related-memory lookup and concept/timeline recall.
5. **Knowledge graph layer**
   - Start with relational edge table (`source_id`, `relation`, `target_id`, metadata) + APIs.
6. **Operational commands**
   - Added in this slice: `engramctl doctor`, `engramctl stats`, `engramctl rebuild-index` alias.
7. **Observability**
   - Expand Prometheus and traces around store/search/promote/dream/graph operations.

## Delivery phases
- **Phase A (now)**: operator hardening + contracts alignment + memory type expansion.
- **Phase B**: promotion + consolidation workers, dedupe, stale handling.
- **Phase C**: graph + concept extraction + dream cycles.
- **Phase D**: Redis/Postgres adapters and MCP-first API surfaces.

## Guardrails
- No rewrite.
- Preserve existing API behavior where possible.
- Use migrations for every schema change.
- Keep local-first UX working while introducing distributed backends.

## Immediate backlog (recommended next 5 slices)
1. Add canonical `schemas/*.json` for memory/citation/summary/concept/relationship/graph contracts.
2. Add migration for memory visibility/governance (`visibility`, `agent_id`, `workspace_id`, `promoted_at`).
3. Add promotion candidate table + scoring worker.
4. Add graph edges schema + `memory.related()` endpoint.
5. Add integration tests for multi-agent isolation and shared workspace recall.

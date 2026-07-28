# Legacy compatibility notes (Milestone 7)

Ralleh Memory v1 keeps older memory automation scripts functional during cutover.

## Wrapper entrypoint

Use `scripts/legacy-memory.sh` as a drop-in command router:

```bash
./scripts/legacy-memory.sh search --q "handoff"
./scripts/legacy-memory.sh curate --file ./payload.json
```

Behavior:

1. If `rmemctl` is present and `rmemd` health check succeeds, the wrapper forwards the command to `rmemctl`.
2. If Ralleh Memory is unavailable, wrapper falls back to `LEGACY_MEMORY_SCRIPT` (if configured).
3. If neither path is available, wrapper exits non-zero and prints explicit failure.

## Environment knobs

- `RALLEH_MEMORY_CONFIG` override config path (default `./configs/example.yaml`)
- `RMEMCTL_BIN` override CLI binary path (default `./bin/rmemctl`)
- `LEGACY_MEMORY_SCRIPT` fallback executable for old JS memory tooling

## Suggested cutover pattern

1. Keep legacy read/debug scripts in place.
2. Route write/search commands through `legacy-memory.sh`.
3. Monitor `rmemctl report` and `/v1/quality/report` for SLO drift.
4. Remove fallback once Ralleh Memory has stable SLO and parity confidence.

## Fallback expectations

- Ralleh Memory outage should degrade to legacy script behavior without data-loss from the wrapper layer.
- Operators should investigate Ralleh Memory health and replay queued jobs before disabling fallback.

# OpenClaw plugin integration

Ralleh Memory ships a native OpenClaw plugin package under `integrations/openclaw-plugin/`.

The plugin makes Ralleh Memory available as:

- a memory corpus supplement, so normal `memory_search` can include Ralleh Memory results;
- explicit tools: `rmem_status`, `rmem_search`, `rmem_get`, and optional `rmem_curate`;
- a prompt supplement that tells the agent Ralleh Memory is a governed, cited memory source;
- HTTP-first access with safe `rmemctl` fallback.

## Install from a local checkout

From the Ralleh Memory repository:

```bash
openclaw plugins install ./integrations/openclaw-plugin
```

Then enable/configure the plugin in OpenClaw config:

```json5
{
  plugins: {
    entries: {
      rmem: {
        enabled: true,
        config: {
          endpoint: "http://127.0.0.1:8787",
          // Prefer a read token for search/get. Use write/admin only if you need rmem_curate.
          apiKey: "${RALLEH_MEMORY_READ_API_KEY}",
          configPath: "~/.config/rmem/rmem.yaml",
          rmemctl: "rmemctl",
          fallbackToCli: true,
          defaultLimit: 5,
          defaultStatus: "accepted",
          defaultMinConfidence: 0
        }
      }
    }
  }
}
```

Restart OpenClaw after plugin install/config changes.

## Configuration

| Field | Default | Purpose |
| --- | --- | --- |
| `endpoint` | `http://127.0.0.1:8787` | Ralleh Memory daemon base URL. |
| `apiKey` | env fallback | Bearer token for Ralleh Memory API. Reads `RALLEH_MEMORY_API_KEY`, `RALLEH_MEMORY_READ_API_KEY`, or `RALLEH_MEMORY_ADMIN_API_KEY` when omitted. |
| `configPath` | `~/.config/rmem/rmem.yaml` | Config path passed to `rmemctl` fallback. |
| `rmemctl` | `rmemctl` | CLI binary used for fallback. |
| `fallbackToCli` | `true` | Use `rmemctl` when HTTP is unavailable or rejects a request. |
| `timeoutMs` | `5000` | HTTP timeout. |
| `defaultLimit` | `5` | Default memory result count. |
| `defaultStatus` | `accepted` | Default memory status filter. |
| `defaultMinConfidence` | `0` | Default confidence threshold. |

## Tools

### `rmem_status`

Checks Ralleh Memory daemon health. If HTTP is unavailable and fallback is enabled, it runs:

```bash
rmemctl health --config <configPath>
```

### `rmem_search`

Searches governed memory:

```json
{
  "query": "OpenClaw integration",
  "limit": 5,
  "status": "accepted",
  "minConfidence": 0.7,
  "includeEvents": false
}
```

### `rmem_get`

Reads a memory object by `object_id`.

### `rmem_curate`

Creates a governed memory object. This tool is marked optional in the manifest and requires a write/admin Ralleh Memory token or a CLI config with write access.

## Safe fallback behavior

The plugin tries HTTP first because it is the normal daemon path and respects API auth/scopes/rate limits. If HTTP fails and `fallbackToCli` is true, the plugin runs `rmemctl` with the configured `configPath`.

If both transports fail, the tool returns a clear error instead of silently returning empty memory.

## Security guidance

- Use a read-scoped token for normal recall.
- Enable `rmem_curate` only for trusted agents/sessions that should write memory.
- Prefer localhost binding for `rmemd` unless you have TLS/reverse-proxy controls.
- Keep `fallbackToCli` enabled only on hosts where `rmemctl` and `rmem.yaml` are trusted.

## Smoke test

With `rmemd` running:

```bash
node integrations/openclaw-plugin/test/smoke-local.js
```

Or run the plugin unit tests:

```bash
node --test integrations/openclaw-plugin/test/*.test.js
```

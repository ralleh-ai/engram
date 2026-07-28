# @isbe/openclaw-rmem

Native OpenClaw plugin for Ralleh Memory governed memory.

See [`../../docs/OPENCLAW_PLUGIN.md`](../../docs/OPENCLAW_PLUGIN.md) for install/configuration details.

## Capabilities

- Registers Ralleh Memory as a memory corpus supplement.
- Adds prompt guidance for governed/cited Ralleh Memory memory.
- Registers tools:
  - `rmem_status`
  - `rmem_search`
  - `rmem_get`
  - `rmem_curate` optional write tool
- Uses HTTP first with safe `rmemctl` fallback.

## Local test

```bash
node --test test/*.test.js
```

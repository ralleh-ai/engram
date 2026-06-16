# ENGRAM v1 Operator Runbook

## Install (canonical: Docker Compose)

```bash
git clone https://github.com/ralleh-ai/ralleh-memory.git /opt/engram
cd /opt/engram
sudo cp deploy/systemd/engramd.env.example /etc/default/engramd
sudoedit /etc/default/engramd
sudo systemctl daemon-reload
sudo systemctl enable --now engramd
```

Validate:

```bash
cd /opt/engram
docker compose ps
docker compose logs --tail=100 engramd
curl -fsS http://127.0.0.1:8787/v1/health
```

## Upgrade

```bash
cd /opt/engram
git pull
sudo systemctl restart engramd
curl -fsS http://127.0.0.1:8787/v1/health
```

## Reindex Qdrant

Run after Qdrant collection changes, embedding changes, or restore:

```bash
cd /opt/engram
docker compose exec engramd engramctl reindex --config /etc/engram/engram.yaml
```

## Retention and compaction

Always review the report before applying cleanup:

```bash
cd /opt/engram
docker compose exec engramd engramctl retention --config /etc/engram/engram.yaml
```

If the report is acceptable, compact explicit cleanup candidates:

```bash
cd /opt/engram
docker compose exec engramd engramctl compact --config /etc/engram/engram.yaml --apply
```

`compact --apply` deletes old raw ingested events and old deprecated memory objects only. Accepted stale memory is review-only and must be corrected/deprecated by a governed workflow before it can become a delete candidate.

## Backup

```bash
cd /opt/engram
docker compose exec engramd engramctl backup --config /etc/engram/engram.yaml --out /app/data/backups/engram-$(date -u +%Y%m%dT%H%M%SZ).sqlite.bak
```

## Restore

Stop the service first to avoid SQLite write races:

```bash
sudo systemctl stop engramd
cd /opt/engram
docker compose run --rm engramd engramctl restore --config /etc/engram/engram.yaml --from /app/data/backups/engram.sqlite.bak
docker compose run --rm engramd engramctl reindex --config /etc/engram/engram.yaml
sudo systemctl start engramd
curl -fsS http://127.0.0.1:8787/v1/health
```

`restore` creates a pre-restore copy of the current SQLite file when one exists.

## Incident triage

1. Check service:

```bash
systemctl status engramd --no-pager
journalctl -u engramd -n 200 --no-pager
cd /opt/engram
docker compose ps
docker compose logs --tail=200 engramd
```

2. Check health and quality:

```bash
cd /opt/engram
docker compose exec engramd engramctl health --config /etc/engram/engram.yaml
docker compose exec engramd engramctl quality --config /etc/engram/engram.yaml
```

3. Check Qdrant collection:

```bash
curl -fsS http://127.0.0.1:6333/collections
```

4. If semantic results are missing but SQLite memory exists, run `docker compose exec engramd engramctl reindex --config /etc/engram/engram.yaml`.

## Rollback

1. Stop service.
2. Check out the previous known-good revision under `/opt/engram` (or restore previous image tags if pinned).
3. Start service and verify health.
4. Restore SQLite backup if schema/data rollback is required.
5. Run health checks before reopening traffic.

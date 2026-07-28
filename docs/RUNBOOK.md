# Ralleh Memory v1 Operator Runbook

## Install (canonical: Docker Compose)

```bash
git clone https://github.com/ralleh-ai/ralleh-memory.git /opt/rmem
cd /opt/rmem
sudo cp deploy/systemd/rmemd.env.example /etc/default/rmemd
sudoedit /etc/default/rmemd
sudo systemctl daemon-reload
sudo systemctl enable --now rmemd
```

Validate:

```bash
cd /opt/rmem
docker compose ps
docker compose logs --tail=100 rmemd
curl -fsS http://127.0.0.1:8787/v1/health
```

## Upgrade

```bash
cd /opt/rmem
git pull
sudo systemctl restart rmemd
curl -fsS http://127.0.0.1:8787/v1/health
```

## Reindex Qdrant

Run after Qdrant collection changes, embedding changes, or restore:

```bash
cd /opt/rmem
docker compose exec rmemd rmemctl reindex --config /etc/rmem/rmem.yaml
```

## Retention and compaction

Always review the report before applying cleanup:

```bash
cd /opt/rmem
docker compose exec rmemd rmemctl retention --config /etc/rmem/rmem.yaml
```

If the report is acceptable, compact explicit cleanup candidates:

```bash
cd /opt/rmem
docker compose exec rmemd rmemctl compact --config /etc/rmem/rmem.yaml --apply
```

`compact --apply` deletes old raw ingested events and old deprecated memory objects only. Accepted stale memory is review-only and must be corrected/deprecated by a governed workflow before it can become a delete candidate.

## Backup

```bash
cd /opt/rmem
docker compose exec rmemd rmemctl backup --config /etc/rmem/rmem.yaml --out /app/data/backups/rmem-$(date -u +%Y%m%dT%H%M%SZ).sqlite.bak
```

## Restore

Stop the service first to avoid SQLite write races:

```bash
sudo systemctl stop rmemd
cd /opt/rmem
docker compose run --rm rmemd rmemctl restore --config /etc/rmem/rmem.yaml --from /app/data/backups/rmem.sqlite.bak
docker compose run --rm rmemd rmemctl reindex --config /etc/rmem/rmem.yaml
sudo systemctl start rmemd
curl -fsS http://127.0.0.1:8787/v1/health
```

`restore` creates a pre-restore copy of the current SQLite file when one exists.

## Incident triage

1. Check service:

```bash
systemctl status rmemd --no-pager
journalctl -u rmemd -n 200 --no-pager
cd /opt/rmem
docker compose ps
docker compose logs --tail=200 rmemd
```

2. Check health and quality:

```bash
cd /opt/rmem
docker compose exec rmemd rmemctl health --config /etc/rmem/rmem.yaml
docker compose exec rmemd rmemctl quality --config /etc/rmem/rmem.yaml
```

3. Check Qdrant collection:

```bash
curl -fsS http://127.0.0.1:6333/collections
```

4. If semantic results are missing but SQLite memory exists, run `docker compose exec rmemd rmemctl reindex --config /etc/rmem/rmem.yaml`.

## Rollback

1. Stop service.
2. Check out the previous known-good revision under `/opt/rmem` (or restore previous image tags if pinned).
3. Start service and verify health.
4. Restore SQLite backup if schema/data rollback is required.
5. Run health checks before reopening traffic.

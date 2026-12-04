# Production Operations & Observability Guide

All deployment templates live under `deploy/` and contain **zero** hardcoded domains, secrets, or personal data. Keep your real domain names, Cloudflare rules, and server inventory in a separate **private operations repository** (`supermoli-ops-private`).

## 1. Recommended Small-to-Medium Production Stack (~100 Users)

- **Compute**: AWS Lightsail (`us-west-2` Oregon), Ubuntu 24.04 LTS, 2 vCPU / 4 GB RAM / 80 GB SSD / 4 TB monthly transfer (~$24/mo) + free attached Static IP.
- **Edge & Anti-Blocking**: Cloudflare Proxy (Orange Cloud) + `Full (strict)` TLS with Cloudflare Origin CA certificate. Restrict AWS Lightsail Firewall port 443 **strictly to Cloudflare IP ranges** so the origin IP is never exposed.
- **Runtime**: Docker Compose (`deploy/compose.prod.yaml`) running hardened read-only `supermoli` + `postgres:16-alpine` + `redis:7-alpine`.
- **Offsite Backup**: Daily encrypted PostgreSQL backups to AWS S3 (`us-west-2`) via `deploy/scripts/backup-to-s3.sh`.
- **Error Tracking**: Opt-in Sentry (free SaaS tier) via `SENTRY_DSN` / `VITE_SENTRY_DSN` with built-in PII & API key scrubbing (`pkg/observability/sentry.go` & `web/src/lib/sentry.ts`).

## 2. Day-to-Day Commands (On Server)

```bash
# Safe rollout with automatic healthcheck & rollback on failure
./deploy/scripts/deploy.sh --image ghcr.io/<org>/supermoli:v1.0.1 --dry-run
./deploy/scripts/deploy.sh --image ghcr.io/<org>/supermoli:v1.0.1

# Run daily encrypted backup to AWS S3
./deploy/scripts/backup-to-s3.sh

# Run health & backup freshness check (wire into cron every 5 min)
python3 deploy/scripts/monitor.py

# Trace a customer-reported Request ID across Nginx + gateway logs (auto-redacted)
./deploy/scripts/trace-request.sh <request-id>
```

## 3. Recommended Cron / Systemd Schedule

```cron
# Every 5 minutes: check containers, /api/status, disk usage, and backup freshness
*/5 * * * * . /etc/supermoli/.env && python3 /opt/supermoli/deploy/scripts/monitor.py >> /var/log/supermoli-monitor.log 2>&1

# Daily 03:30 UTC: encrypted PostgreSQL dump -> AWS S3
30 3 * * * /opt/supermoli/deploy/scripts/backup-to-s3.sh >> /var/log/supermoli-backup.log 2>&1
```

## 4. Secret File Permissions Checklist

```bash
sudo mkdir -p /etc/supermoli/secrets
sudo chmod 0700 /etc/supermoli /etc/supermoli/secrets
# Owned by root or container UID 10001 read-only:
# /etc/supermoli/.env (chmod 0600)
# /etc/supermoli/secrets/stripe_api_key (chmod 0440)
# /etc/supermoli/secrets/stripe_webhook_secret (chmod 0440)
# /etc/supermoli/secrets/backup_passphrase (chmod 0400)
```

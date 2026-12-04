#!/usr/bin/env bash
# =============================================================================
# SuperMoli Encrypted PostgreSQL Backup to AWS S3 (us-west-2)
# Runs via systemd timer or cron daily (e.g. 03:30 UTC).
# =============================================================================
set -euo pipefail

ENV_FILE="${ENV_FILE:-/etc/supermoli/.env}"
COMPOSE_FILE="${COMPOSE_FILE:-deploy/compose.prod.yaml}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/supermoli}"
DRY_RUN=false

if [[ "${1:-}" == "--dry-run" ]]; then
  DRY_RUN=true
fi

set -a
# shellcheck source=/dev/null
source "$ENV_FILE"
set +a

TIMESTAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_DIR="${BACKUP_DIR}/${TIMESTAMP}"
ENC_FILE="${OUT_DIR}/postgres.sql.gz.enc"
SHA_FILE="${OUT_DIR}/postgres.sql.gz.enc.sha256"
META_FILE="${BACKUP_DIR}/latest.json"

if [[ -z "${BACKUP_PASSPHRASE_FILE:-}" || ! -f "$BACKUP_PASSPHRASE_FILE" ]]; then
  echo "ERROR: BACKUP_PASSPHRASE_FILE is missing: ${BACKUP_PASSPHRASE_FILE:-<unset>}" >&2
  exit 1
fi

if [[ "$DRY_RUN" == "true" ]]; then
  echo "[backup] DRY RUN OK. Would dump ${POSTGRES_DB:-supermoli} -> ${ENC_FILE} -> ${S3_BACKUP_BUCKET:-<local-only>}"
  exit 0
fi

mkdir -p "$OUT_DIR"
chmod 0700 "$BACKUP_DIR" "$OUT_DIR"

echo "[backup] Dumping and encrypting PostgreSQL (${TIMESTAMP})..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" exec -T postgres \
  pg_dump -U "${POSTGRES_USER:-supermoli}" -d "${POSTGRES_DB:-supermoli}" --no-owner --no-acl \
  | gzip -9 \
  | openssl enc -aes-256-cbc -pbkdf2 -iter 200000 -salt -pass "file:${BACKUP_PASSPHRASE_FILE}" -out "$ENC_FILE"

chmod 0600 "$ENC_FILE"
sha256sum "$ENC_FILE" > "$SHA_FILE"
BYTES="$(stat -c%s "$ENC_FILE")"

if [[ "$BYTES" -le 0 ]]; then
  echo "ERROR: Encrypted backup is empty!" >&2
  exit 1
fi

S3_URI=""
if [[ -n "${S3_BACKUP_BUCKET:-}" ]]; then
  S3_URI="${S3_BACKUP_BUCKET%/}/${TIMESTAMP}/postgres.sql.gz.enc"
  echo "[backup] Uploading to ${S3_URI}..."
  aws s3 cp "$ENC_FILE" "$S3_URI" --region "${AWS_REGION:-us-west-2}" --sse AES256
  aws s3 cp "$SHA_FILE" "${S3_BACKUP_BUCKET%/}/${TIMESTAMP}/postgres.sql.gz.enc.sha256" --region "${AWS_REGION:-us-west-2}" --sse AES256
fi

# Record latest metadata for monitor.py freshness checks
cat > "$META_FILE" <<EOF
{
  "timestamp_utc": "${TIMESTAMP}",
  "created_epoch": $(date -u +%s),
  "bytes": ${BYTES},
  "s3_uri": "${S3_URI}",
  "status": "OK"
}
EOF

# Retain last 7 days locally (S3 lifecycle handles 30-day retention)
find "$BACKUP_DIR" -maxdepth 1 -mindepth 1 -type d -mtime +7 -exec rm -rf {} +
echo "[backup] SUCCESS: ${BYTES} bytes archived (${TIMESTAMP})."

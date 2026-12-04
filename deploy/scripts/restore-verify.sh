#!/usr/bin/env bash
# =============================================================================
# SuperMoli Automated Encrypted Backup Restore Drill
# Spins up a disposable PostgreSQL 16 container, verifies SHA256, decrypts the
# latest backup (local or S3), restores it, verifies core tables, and cleans up.
# Usage:
#   ./deploy/scripts/restore-verify.sh [--from-s3] [--dry-run]
# =============================================================================
set -euo pipefail

ENV_FILE="${ENV_FILE:-/etc/supermoli/.env}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/supermoli}"
FROM_S3=false
DRY_RUN=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --from-s3) FROM_S3=true; shift ;;
    --dry-run) DRY_RUN=true; shift ;;
    --env-file) ENV_FILE="$2"; shift 2 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

set -a
# shellcheck source=/dev/null
source "$ENV_FILE"
set +a

if [[ -z "${BACKUP_PASSPHRASE_FILE:-}" || ! -f "$BACKUP_PASSPHRASE_FILE" ]]; then
  echo "ERROR: BACKUP_PASSPHRASE_FILE not found: ${BACKUP_PASSPHRASE_FILE:-<unset>}" >&2
  exit 1
fi

META_FILE="${BACKUP_DIR}/latest.json"
if [[ ! -f "$META_FILE" ]]; then
  echo "ERROR: Backup metadata not found: ${META_FILE}" >&2
  exit 1
fi

TS="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["timestamp_utc"])' "$META_FILE")"
S3_URI="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("s3_uri",""))' "$META_FILE")"

if [[ "$DRY_RUN" == "true" ]]; then
  echo "[restore-drill] DRY RUN OK. Target backup=${TS} from_s3=${FROM_S3} s3_uri=${S3_URI:-<local>}"
  exit 0
fi

WORK_DIR="$(mktemp -d)"
CONTAINER_NAME="supermoli-restore-drill-${TS}"
cleanup() {
  docker rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

ENC_FILE="${WORK_DIR}/postgres.sql.gz.enc"
SHA_FILE="${WORK_DIR}/postgres.sql.gz.enc.sha256"

if [[ "$FROM_S3" == "true" && -n "$S3_URI" ]]; then
  echo "[restore-drill] Downloading encrypted backup from ${S3_URI}..."
  aws s3 cp "$S3_URI" "$ENC_FILE" --region "${AWS_REGION:-us-west-2}"
  aws s3 cp "${S3_URI}.sha256" "$SHA_FILE" --region "${AWS_REGION:-us-west-2}"
else
  cp "${BACKUP_DIR}/${TS}/postgres.sql.gz.enc" "$ENC_FILE"
  cp "${BACKUP_DIR}/${TS}/postgres.sql.gz.enc.sha256" "$SHA_FILE"
fi

echo "[restore-drill] Verifying SHA256 checksum..."
EXPECTED_SHA="$(awk '{print $1}' "$SHA_FILE")"
ACTUAL_SHA="$(sha256sum "$ENC_FILE" | awk '{print $1}')"
if [[ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]]; then
  echo "ERROR: SHA256 mismatch! expected=${EXPECTED_SHA} actual=${ACTUAL_SHA}" >&2
  exit 1
fi

echo "[restore-drill] Starting disposable PostgreSQL 16 container (${CONTAINER_NAME})..."
docker run -d --name "$CONTAINER_NAME" \
  -e POSTGRES_USER=drill \
  -e POSTGRES_PASSWORD=drill_temp_pass \
  -e POSTGRES_DB=drill_db \
  postgres:16-alpine >/dev/null

for ((i=1; i<=30; i++)); do
  if docker exec "$CONTAINER_NAME" pg_isready -U drill -d drill_db >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

echo "[restore-drill] Decrypting and restoring backup into disposable database..."
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass "file:${BACKUP_PASSPHRASE_FILE}" -in "$ENC_FILE" \
  | gunzip -c \
  | docker exec -i "$CONTAINER_NAME" psql -v ON_ERROR_STOP=1 -U drill -d drill_db >/dev/null

echo "[restore-drill] Verifying restored core tables..."
TABLE_SUMMARY="$(docker exec "$CONTAINER_NAME" psql -U drill -d drill_db -tAc \
  "SELECT 'users=' || (SELECT count(*) FROM users) || ', top_ups=' || (SELECT count(*) FROM top_ups) || ', logs=' || (SELECT count(*) FROM logs);")"

echo "[restore-drill] PASS (${TS}): ${TABLE_SUMMARY}"

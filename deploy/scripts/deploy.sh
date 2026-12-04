#!/usr/bin/env bash
# =============================================================================
# SuperMoli Safe Deploy & Auto-Rollback Script
# Usage:
#   ./deploy/scripts/deploy.sh --image ghcr.io/your-org/supermoli:v1.0.1
#   ./deploy/scripts/deploy.sh --image ghcr.io/your-org/supermoli:v1.0.1 --dry-run
# =============================================================================
set -euo pipefail

ENV_FILE="${ENV_FILE:-/etc/supermoli/.env}"
COMPOSE_FILE="${COMPOSE_FILE:-deploy/compose.prod.yaml}"
HEALTH_URL="${HEALTH_URL:-http://127.0.0.1:3000/api/status}"
NEW_IMAGE=""
DRY_RUN=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --image) NEW_IMAGE="$2"; shift 2 ;;
    --env-file) ENV_FILE="$2"; shift 2 ;;
    --compose-file) COMPOSE_FILE="$2"; shift 2 ;;
    --dry-run) DRY_RUN=true; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$NEW_IMAGE" ]]; then
  echo "Usage: $0 --image <immutable-image-tag> [--dry-run]" >&2
  exit 2
fi
if [[ "$NEW_IMAGE" == *":latest" ]]; then
  echo "ERROR: Refusing to deploy mutable :latest tag. Pin a version or digest." >&2
  exit 2
fi
if [[ ! -f "$ENV_FILE" ]]; then
  echo "ERROR: Env file not found: $ENV_FILE" >&2
  exit 1
fi

PREV_IMAGE="$(grep -E '^APP_IMAGE=' "$ENV_FILE" | head -n1 | cut -d= -f2- || true)"
echo "[deploy] Previous image : ${PREV_IMAGE:-<none>}"
echo "[deploy] Candidate image: ${NEW_IMAGE}"

if [[ "$DRY_RUN" == "true" ]]; then
  echo "[deploy] DRY RUN OK. Would pull ${NEW_IMAGE}, restart supermoli, and verify ${HEALTH_URL}."
  exit 0
fi

wait_healthy() {
  local retries=30
  for ((i=1; i<=retries; i++)); do
    if curl -fsS --max-time 3 "$HEALTH_URL" >/dev/null 2>&1; then
      return 0
    fi
    sleep 2
  done
  return 1
}

echo "[deploy] Pulling candidate image..."
docker pull "$NEW_IMAGE"

# Update APP_IMAGE atomically
TMP_ENV="$(mktemp)"
grep -v '^APP_IMAGE=' "$ENV_FILE" > "$TMP_ENV"
echo "APP_IMAGE=${NEW_IMAGE}" >> "$TMP_ENV"
chmod 0600 "$TMP_ENV"
mv "$TMP_ENV" "$ENV_FILE"

echo "[deploy] Rolling out supermoli..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" up -d --no-deps supermoli

if wait_healthy; then
  echo "[deploy] SUCCESS: ${NEW_IMAGE} is healthy at ${HEALTH_URL}."
  exit 0
fi

echo "[deploy] ERROR: Candidate ${NEW_IMAGE} failed healthcheck! Rolling back to ${PREV_IMAGE}..." >&2
if [[ -n "$PREV_IMAGE" ]]; then
  TMP_ENV="$(mktemp)"
  grep -v '^APP_IMAGE=' "$ENV_FILE" > "$TMP_ENV"
  echo "APP_IMAGE=${PREV_IMAGE}" >> "$TMP_ENV"
  chmod 0600 "$TMP_ENV"
  mv "$TMP_ENV" "$ENV_FILE"
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" up -d --no-deps supermoli
  if wait_healthy; then
    echo "[deploy] ROLLBACK SUCCEEDED: Restored ${PREV_IMAGE}." >&2
  else
    echo "[deploy] CRITICAL: Rollback healthcheck also failed! Inspect docker logs immediately." >&2
  fi
fi
exit 1

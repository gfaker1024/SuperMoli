#!/usr/bin/env bash
# =============================================================================
# SuperMoli Safe Deploy, Post-Deploy Smoke Checks & Auto-Rollback Script
# Usage:
#   ./deploy/scripts/deploy.sh --image ghcr.io/your-org/supermoli:v1.0.1
#   ./deploy/scripts/deploy.sh --image ghcr.io/your-org/supermoli:v1.0.1 --dry-run
# =============================================================================
set -euo pipefail

ENV_FILE="${ENV_FILE:-/etc/supermoli/.env}"
COMPOSE_FILE="${COMPOSE_FILE:-deploy/compose.prod.yaml}"
BASE_URL="${BASE_URL:-http://127.0.0.1:3000}"
HEALTH_URL="${BASE_URL}/api/status"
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
  echo "[deploy] DRY RUN OK. Would pull ${NEW_IMAGE}, restart supermoli, run smoke assertions against ${BASE_URL}, and rollback on failure."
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

run_smoke_assertions() {
  local status_json
  status_json="$(curl -fsS --max-time 5 "$HEALTH_URL")"
  # Assert fail-closed admission & self-service flags match ENV_FILE expectations
  python3 - "$ENV_FILE" "$status_json" <<'PY'
import json, sys

env_path, raw_json = sys.argv[1], sys.argv[2]
env = {}
with open(env_path, encoding="utf-8") as fh:
    for line in fh:
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        env[k.strip()] = v.strip().strip('"').strip("'")

payload = json.loads(raw_json)
if not payload.get("success"):
    raise SystemExit("SMOKE FAIL: /api/status returned success != true")
data = payload.get("data") or {}

if env.get("ONBOARDING_INVITE_ONLY", "true").lower() == "true":
    if data.get("onboarding_invite_only") is not True or data.get("register_enabled") is not False:
        raise SystemExit(f"SMOKE FAIL: invite-only drift detected (invite_only={data.get('onboarding_invite_only')}, register_enabled={data.get('register_enabled')})")

if env.get("ACCOUNT_PASSWORD_RECOVERY_ENABLED", "false").lower() == "false":
    if data.get("password_reset_enabled") is True:
        raise SystemExit("SMOKE FAIL: password_reset_enabled drifted to true")

if env.get("ACCOUNT_EMAIL_BINDING_ENABLED", "false").lower() == "false":
    if data.get("email_binding_enabled") is True:
        raise SystemExit("SMOKE FAIL: email_binding_enabled drifted to true")

print("[smoke] /api/status fail-closed assertions PASSED")
PY

  # Assert unsigned Stripe webhook is rejected (400/401/403), never 200 or 500
  local wh_code
  wh_code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 -X POST "${BASE_URL}/api/stripe/webhook" -H 'Content-Type: application/json' -d '{}')"
  if [[ "$wh_code" != "400" && "$wh_code" != "401" && "$wh_code" != "403" ]]; then
    echo "SMOKE FAIL: unsigned POST /api/stripe/webhook returned unexpected HTTP ${wh_code}" >&2
    return 1
  fi
  echo "[smoke] Unsigned Stripe webhook rejection PASSED (HTTP ${wh_code})"
  return 0
}

echo "[deploy] Pulling candidate image..."
docker pull "$NEW_IMAGE"

TMP_ENV="$(mktemp)"
grep -v '^APP_IMAGE=' "$ENV_FILE" > "$TMP_ENV"
echo "APP_IMAGE=${NEW_IMAGE}" >> "$TMP_ENV"
chmod 0600 "$TMP_ENV"
mv "$TMP_ENV" "$ENV_FILE"

echo "[deploy] Rolling out supermoli..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" up -d --no-deps supermoli

if wait_healthy && run_smoke_assertions; then
  echo "[deploy] SUCCESS: ${NEW_IMAGE} passed healthcheck and smoke assertions."
  exit 0
fi

echo "[deploy] ERROR: Candidate ${NEW_IMAGE} failed healthcheck or smoke assertions! Rolling back to ${PREV_IMAGE}..." >&2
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

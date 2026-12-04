#!/usr/bin/env bash
# =============================================================================
# SuperMoli Request-ID Diagnostic Helper (Beginner-Friendly)
# Usage: ./deploy/scripts/trace-request.sh <request-id>
# =============================================================================
set -euo pipefail

REQ_ID="${1:-}"
if [[ -z "$REQ_ID" ]]; then
  echo "Usage: $0 <request-id>" >&2
  exit 2
fi
if [[ ! "$REQ_ID" =~ ^[A-Za-z0-9._-]{6,128}$ ]]; then
  echo "ERROR: Invalid request ID format." >&2
  exit 2
fi

ENV_FILE="${ENV_FILE:-/etc/supermoli/.env}"
COMPOSE_FILE="${COMPOSE_FILE:-deploy/compose.prod.yaml}"

redact() {
  sed -E \
    -e 's/(sk-[A-Za-z0-9_-]{8,}|sk_(live|test)_[A-Za-z0-9]{8,}|rk_(live|test)_[A-Za-z0-9]{8,}|whsec_[A-Za-z0-9]{8,})/[REDACTED_SECRET]/g' \
    -e 's/Bearer [A-Za-z0-9._-]{8,}/Bearer [REDACTED]/gi'
}

echo "=== Nginx Access Logs (req_id=${REQ_ID}) ==="
if [[ -r /var/log/nginx/supermoli-access.log ]]; then
  grep -F "$REQ_ID" /var/log/nginx/supermoli-access.log | tail -n 20 | redact || echo "(no nginx matches)"
else
  echo "(nginx log not readable or not configured)"
fi

echo ""
echo "=== SuperMoli Container Logs (req_id=${REQ_ID}) ==="
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" logs --tail=2000 supermoli 2>&1 \
  | grep -F "$REQ_ID" | tail -n 40 | redact || echo "(no container log matches)"

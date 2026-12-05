#!/usr/bin/env bash
# Completa Antigravity OAuth relayando la URL de callback localhost a CLIProxyAPI.
# No instala nada. Requiere curl y MANAGEMENT_PASSWORD.
set -euo pipefail

FULL_URL="${1:-}"
if [ -z "${FULL_URL}" ]; then
  printf 'Pega la URL COMPLETA (http://localhost:51121/oauth-callback?...code...&state...): '
  IFS= read -r FULL_URL
fi
if [ -z "${FULL_URL}" ]; then echo 'ERROR: falta el link completo' >&2; exit 1; fi

BASE="${MANAGEMENT_BASE_URL:-${RENDER_EXTERNAL_URL:-http://127.0.0.1:${PORT:-8317}}}"
BASE="${BASE%/}"
SECRET="${MANAGEMENT_PASSWORD:?exporta MANAGEMENT_PASSWORD}"

json_escape() { printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'; }
printf -v BODY '{"provider":"antigravity","redirect_url":"%s"}' "$(json_escape "${FULL_URL}")"

curl -sS -X POST "${BASE}/v8/management/oauth/callback" \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer ${SECRET}" \
  --data "${BODY}"
printf '\n'

curl -sS "${BASE}/v8/management/oauth/status" -H "Authorization: Bearer ${SECRET}"
printf '\n'

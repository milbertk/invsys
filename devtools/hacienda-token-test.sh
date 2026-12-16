#!/usr/bin/env bash
# invsys #7 (2026-11-23) — test the Hacienda LOGIN (token) of an ATV API user.
#
# It uses the addresses of hacienda_endpoints.json (or HACIENDA_ENDPOINTS_FILE),
# the same file invsys reads. Nothing is saved: the password is typed hidden,
# sent to curl through stdin (not visible in the process list) and the token
# is NEVER printed.
#
# Usage (from the invsys folder):
#   devtools/hacienda-token-test.sh            # sandbox (tests) — default
#   devtools/hacienda-token-test.sh production # real environment
#
# Sandbox user looks like: cpj-3-101-123456@stag.comprobanteselectronicos.go.cr
# Production user:         cpj-3-101-123456@prod.comprobanteselectronicos.go.cr
set -euo pipefail
cd "$(dirname "$0")/.."

ENVIRONMENT="$(echo "${1:-sandbox}" | tr '[:upper:]' '[:lower:]')"
case "$ENVIRONMENT" in
  sandbox|production) ;;
  *) echo "Use: $0 [sandbox|production]"; exit 2 ;;
esac

for tool in curl python3; do
  command -v "$tool" >/dev/null || { echo "✗ $tool is not installed"; exit 2; }
done

FILE="${HACIENDA_ENDPOINTS_FILE:-hacienda_endpoints.json}"
if [[ -f "$FILE" ]]; then
  echo "Addresses from: $FILE"
  mapfile -t VALUES < <(python3 -c '
import json, sys
c = json.load(open(sys.argv[1]))[sys.argv[2]]
print(c["tokenUrl"]); print(c["clientId"]); print(c["receptionUrl"])
' "$FILE" "$ENVIRONMENT")
else
  echo "No $FILE: using the official addresses (same as invsys)."
  if [[ "$ENVIRONMENT" == "sandbox" ]]; then
    VALUES=("https://idp.comprobanteselectronicos.go.cr/auth/realms/rut-stag/protocol/openid-connect/token"
            "api-stag" "https://api-sandbox.comprobanteselectronicos.go.cr/recepcion/v1/")
  else
    VALUES=("https://idp.comprobanteselectronicos.go.cr/auth/realms/rut/protocol/openid-connect/token"
            "api-prod" "https://api.comprobanteselectronicos.go.cr/recepcion/v1/")
  fi
fi
TOKEN_URL="${VALUES[0]}"; CLIENT_ID="${VALUES[1]}"; RECEPTION_URL="${VALUES[2]}"

echo "Environment:   $ENVIRONMENT"
echo "Login address: $TOKEN_URL"
echo "Client:        $CLIENT_ID"
echo "Reception:     $RECEPTION_URL"
echo

read -rp "ATV API user: " ATV_USER
read -rsp "ATV API password (hidden): " ATV_PASSWORD; echo
[[ -n "$ATV_USER" && -n "$ATV_PASSWORD" ]] || { echo "✗ user and password are required"; exit 2; }

if [[ "$ENVIRONMENT" == "sandbox" && "$ATV_USER" != *"@stag."* ]]; then
  echo "! Warning: a sandbox user usually ends with @stag.comprobanteselectronicos.go.cr"
fi
if [[ "$ENVIRONMENT" == "production" && "$ATV_USER" == *"@stag."* ]]; then
  echo "! Warning: this looks like a TEST user, but you chose production"
fi

# 1) Login: the body comes back in a variable, never in a file.
RESPONSE="$(printf '%s' "$ATV_PASSWORD" | curl -sS --max-time 30 -w $'\n%{http_code}' -X POST "$TOKEN_URL" \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data-urlencode "client_id=$CLIENT_ID" \
  --data-urlencode "grant_type=password" \
  --data-urlencode "username=$ATV_USER" \
  --data-urlencode "password@-")" || { echo "✗ Could not reach $TOKEN_URL (network / firewall?)"; exit 1; }
unset ATV_PASSWORD
STATUS="${RESPONSE##*$'\n'}"
BODY="${RESPONSE%$'\n'*}"

if [[ "$STATUS" != "200" ]]; then
  REASON="$(printf '%s' "$BODY" | python3 -c 'import json,sys
try:
  d=json.load(sys.stdin); print(d.get("error_description") or d.get("error") or "")
except Exception: print("")')"
  echo "✗ Login FAILED (HTTP $STATUS) ${REASON}"
  echo "  401 / invalid_grant = wrong user or password, or a $([[ $ENVIRONMENT == sandbox ]] && echo production || echo test) user in the wrong environment."
  exit 1
fi

read -r EXPIRES ACCESS_TOKEN < <(printf '%s' "$BODY" | python3 -c 'import json,sys
d=json.load(sys.stdin); print(d.get("expires_in","?"), d.get("access_token",""))')
echo "✓ Login OK: Hacienda gave a token (valid for ${EXPIRES} seconds). The token is not shown."

# 2) Reception API with that token (only reads: asks for the list of documents).
RECEPTION_STATUS="$(curl -sS --max-time 30 -o /dev/null -w '%{http_code}' \
  -H "Authorization: Bearer $ACCESS_TOKEN" "${RECEPTION_URL%/}/comprobantes?offset=0&limit=1")" || RECEPTION_STATUS="no answer"
unset ACCESS_TOKEN
case "$RECEPTION_STATUS" in
  200|204|206) echo "✓ Reception API answered HTTP $RECEPTION_STATUS: address and token work." ;;
  401|403)     echo "✗ Reception API refused the token (HTTP $RECEPTION_STATUS): check receptionUrl and the environment." ;;
  *)           echo "! Reception API answered HTTP $RECEPTION_STATUS (the login worked; check receptionUrl in $FILE)." ;;
esac

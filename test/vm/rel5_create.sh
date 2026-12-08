#!/usr/bin/env bash
# test/vm/rel5_create.sh - Guarded REL-5 app create + auto_deploy setup for dermaga-vm.
# Aborts on any non-2xx HTTP status so follow-up PATCH calls never run against a null app ID.
# Usage: test/vm/rel5_create.sh [BASE_URL] [PASSWORD_FILE] [APP_NAME] [REPO] [DOMAIN]
set -euo pipefail

BASE_URL="${1:-http://127.0.0.1:7070}"
PASS_FILE="${2:-tmp/evidence/M7/vm-panel-pass.txt}"
APP_NAME="${3:-testapp}"
REPO="${4:-r3p-dev/dermaga-test-app}"
DOMAIN="${5:-testapp.dermaga.test}"

if [[ ! -r "$PASS_FILE" ]]; then
  echo "FAIL: password file not readable: $PASS_FILE" >&2
  exit 1
fi

COOKIE_JAR="$(mktemp)"
BODY_FILE="$(mktemp)"
trap 'rm -f "$COOKIE_JAR" "$BODY_FILE"' EXIT

PASS="$(cat "$PASS_FILE")"
LOGIN_CODE="$(curl -sS -o "$BODY_FILE" -w '%{http_code}' -c "$COOKIE_JAR" \
  -H "Content-Type: application/json" \
  -H "Origin: $BASE_URL" \
  -d "$(python3 -c 'import json,sys; print(json.dumps({"password": sys.argv[1]}))' "$PASS")" \
  "$BASE_URL/api/auth/login")"
if [[ "$LOGIN_CODE" -lt 200 || "$LOGIN_CODE" -ge 300 ]]; then
  echo "FAIL: POST /api/auth/login returned HTTP $LOGIN_CODE: $(cat "$BODY_FILE")" >&2
  exit 1
fi

CREATE_PAYLOAD="$(python3 -c 'import json,sys; print(json.dumps({
  "name": sys.argv[1],
  "repo_full_name": sys.argv[2],
  "branch": "main",
  "port": 8080,
  "health_type": "http",
  "health_path": "/",
  "domain": sys.argv[3],
}))' "$APP_NAME" "$REPO" "$DOMAIN")"

CREATE_CODE="$(curl -sS -o "$BODY_FILE" -w '%{http_code}' -b "$COOKIE_JAR" \
  -H "Content-Type: application/json" \
  -H "Origin: $BASE_URL" \
  -d "$CREATE_PAYLOAD" \
  "$BASE_URL/api/apps")"
if [[ "$CREATE_CODE" -lt 200 || "$CREATE_CODE" -ge 300 ]]; then
  echo "FAIL: POST /api/apps returned HTTP $CREATE_CODE: $(cat "$BODY_FILE")" >&2
  exit 1
fi

APP_ID="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); app_id=d.get("app",{}).get("id"); assert isinstance(app_id,str) and app_id, f"missing app.id in {d}"; print(app_id)' "$BODY_FILE")"
echo "Created app $APP_NAME ($APP_ID)"

PATCH_CODE="$(curl -sS -o "$BODY_FILE" -w '%{http_code}' -X PATCH -b "$COOKIE_JAR" \
  -H "Content-Type: application/json" \
  -H "Origin: $BASE_URL" \
  -d '{"branch":"main","port":8080,"health_type":"http","health_path":"/","auto_deploy":true}' \
  "$BASE_URL/api/apps/$APP_ID")"
if [[ "$PATCH_CODE" -lt 200 || "$PATCH_CODE" -ge 300 ]]; then
  echo "FAIL: PATCH /api/apps/$APP_ID returned HTTP $PATCH_CODE: $(cat "$BODY_FILE")" >&2
  exit 1
fi

echo "PASS: REL-5 created $APP_NAME ($APP_ID) and enabled auto_deploy"

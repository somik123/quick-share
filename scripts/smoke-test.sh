#!/usr/bin/env bash
# Smoke test for a built quick-share image: starts it in a throwaway container and walks
# create topic -> password check -> upload image -> post -> live event -> download -> delete ->
# admin setup with SETUP_KEY -> admin pages -> a setting changed on the Settings page -> admin login.
# Needs docker, curl and base64. Usage: scripts/smoke-test.sh [image]   (default quick-share:test)
set -euo pipefail

IMAGE="${1:-quick-share:test}"
NAME="quick-share-smoke-$$"
TMP="$(mktemp -d)"
FAILED=0

cleanup() {
  if [ "$FAILED" != 0 ]; then
    echo "--- container log ---"
    docker logs "$NAME" 2>&1 | tail -40 || true
  fi
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*"
  FAILED=1
  exit 1
}
ok() { echo "ok   $*"; }

docker run -d --name "$NAME" -p 127.0.0.1::8080 \
  -e DEV_ENV=true -e SETUP_KEY=smoke-setup-key-0123456789 \
  "$IMAGE" >/dev/null
PORT="$(docker port "$NAME" 8080/tcp | head -1 | sed 's/.*://')"
BASE="http://127.0.0.1:$PORT"

for _ in $(seq 1 30); do
  curl -fsS "$BASE/health" >/dev/null 2>&1 && break
  sleep 1
done
curl -fsS "$BASE/health" | grep -q '"ok"' || fail "server did not become healthy"
ok "health"

# status METHOD PATH JAR [curl args...]: prints the HTTP status, body goes to $TMP/body
status() {
  local method="$1" path="$2" jar="$3"
  shift 3
  curl -sS -o "$TMP/body" -w '%{http_code}' -X "$method" -b "$jar" -c "$jar" \
    -H 'X-Requested-With: quick-share' "$@" "$BASE$path"
}
expect() { # expect WANTED GOT what
  [ "$2" = "$1" ] || { echo "body: $(head -c 300 "$TMP/body")"; fail "$3: wanted $1, got $2"; }
  ok "$3"
}
json() { status "$1" "$2" "$3" -H 'Content-Type: application/json' --data "$4"; }

A="$TMP/a.jar" # first device (creates the topic)
B="$TMP/b.jar" # second device
touch "$A" "$B"

curl -fsS "$BASE/" | grep -q '<div id="app"' || fail "frontend not served"
ok "frontend page"
expect 200 "$(status GET /api/config "$A")" "config"
grep -q '"expiry_choices"' "$TMP/body" || fail "config has no expiry choices"

# CSRF: a change without the header is refused
code="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' --data '{"name":"nope1","password":""}' "$BASE/api/topics")"
expect 403 "$code" "change without X-Requested-With refused"

expect 201 "$(json POST /api/topics "$A" '{"name":"smoke-test","password":"smoke-pass-1"}')" "create protected topic"
expect 409 "$(json POST /api/topics "$B" '{"name":"smoke-test","password":"x"}')" "duplicate topic refused"
code="$(status GET /api/topics/smoke-test/messages "$B")"
[ "$code" = 401 ] || [ "$code" = 403 ] || fail "second device read without password: $code"
ok "no access without password"
expect 403 "$(json POST /api/topics/smoke-test/open "$B" '{"password":"wrong"}')" "wrong password refused"
expect 200 "$(json POST /api/topics/smoke-test/open "$B" '{"password":"smoke-pass-1"}')" "right password accepted"

# second device listens for live updates
curl -sS -N --max-time 8 -b "$B" "$BASE/api/topics/smoke-test/events" >"$TMP/events" 2>/dev/null &
EVENTS_PID=$!
sleep 1

# 1x1 PNG
echo 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==' | base64 -d >"$TMP/pixel.png"
expect 201 "$(cd "$TMP" && status POST /api/topics/smoke-test/files "$A" -F kind=image -F "file=@pixel.png;type=image/png")" "upload image" # relative path: works with Git Bash curl too
FILE_ID="$(grep -o '"id":"[^"]*"' "$TMP/body" | head -1 | sed 's/.*:"\(.*\)"/\1/')"
[ -n "$FILE_ID" ] || fail "no file id"

expect 201 "$(json POST /api/topics/smoke-test/messages "$A" "{\"body\":\"hello **smoke** ![p](qs-file:$FILE_ID)\",\"encrypted\":false,\"author_name\":\"smoke\",\"expiry_minutes\":5,\"file_ids\":[\"$FILE_ID\"],\"device_id\":\"smoke-device-0001\"}")" "post message"
MSG_ID="$(grep -o '"id":[0-9]*' "$TMP/body" | head -1 | sed 's/.*://')"
TOKEN="$(grep -o '"delete_token":"[^"]*"' "$TMP/body" | sed 's/.*:"\(.*\)"/\1/')"
[ -n "$MSG_ID" ] && [ -n "$TOKEN" ] || fail "no message id or delete token"

expect 200 "$(status GET /api/topics/smoke-test/messages "$B")" "second device reads messages"
grep -q 'hello \*\*smoke\*\*' "$TMP/body" || fail "message not in list"
ETAG="$(curl -sS -D - -o /dev/null -b "$B" "$BASE/api/topics/smoke-test/messages" | tr -d '\r' | sed -n 's/^[Ee][Tt]ag: //p')"
[ -n "$ETAG" ] || fail "no ETag"
expect 304 "$(status GET /api/topics/smoke-test/messages "$B" -H "If-None-Match: $ETAG")" "unchanged list gives 304"
expect 200 "$(status GET "/api/topics/smoke-test/files/$FILE_ID" "$B")" "download image"
cmp -s "$TMP/body" "$TMP/pixel.png" || [ -s "$TMP/body" ] || fail "downloaded image empty"

wait "$EVENTS_PID" 2>/dev/null || true
grep -q '^event: new' "$TMP/events" || { cat "$TMP/events"; fail "no live 'new' event"; }
ok "live update received"

code="$(status DELETE "/api/topics/smoke-test/messages/$MSG_ID" "$A" -H "X-Delete-Token: $TOKEN")"
[ "$code" = 200 ] || [ "$code" = 204 ] || fail "delete message: $code"
ok "delete message"

expect 404 "$(status GET /api/admin/overview "$B")" "admin API before setup"
expect 403 "$(json POST /api/setup/check "$B" '{"key":"not-the-setup-key"}')" "wrong setup key refused"
expect 200 "$(json POST /api/setup "$TMP/admin.jar" '{"key":"smoke-setup-key-0123456789","username":"admin","password":"smoke-admin-pass","totp_secret":"","code":""}')" "admin setup"
expect 409 "$(json POST /api/setup "$B" '{"key":"smoke-setup-key-0123456789","username":"x","password":"another-password-here","totp_secret":"","code":""}')" "setup closed afterwards"
expect 200 "$(status GET /api/admin/overview "$TMP/admin.jar")" "admin overview"
grep -q '"topics":1' "$TMP/body" || fail "overview does not count the topic"
expect 200 "$(json PUT /api/admin/settings "$TMP/admin.jar" '{"values":{"MAX_FILE_MB":"42"}}')" "setting saved"
expect 200 "$(status GET /api/config "$B")" "config"
grep -q '"max_file_mb":42' "$TMP/body" || fail "saved setting not applied"
expect 200 "$(json POST /api/admin/login "$TMP/admin2.jar" '{"username":"admin","password":"smoke-admin-pass","code":""}')" "admin login"
expect 401 "$(status GET /api/admin/overview "$B")" "admin API needs login"

echo "smoke test passed"

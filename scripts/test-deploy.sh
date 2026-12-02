#!/usr/bin/env bash
# Tests deploy/compose.yaml and deploy/nginx.conf: builds the image, starts the app behind nginx
# (plain HTTP on port 80, without the TLS lines), and uploads a file through nginx with curl.
# Needs Docker. Usage: ./scripts/test-deploy.sh
set -euo pipefail
cd "$(dirname "$0")/.."

image=upload-only:deploy-test
project=upload-only-deploy-test
work=$(mktemp -d)
compose() { docker compose -p "$project" -f "$work/compose.yaml" "$@"; }
cleanup() {
    compose down -v >/dev/null 2>&1 || true
    rm -rf "$work"
}
trap cleanup EXIT

echo "== Build the image"
docker build --quiet -t "$image" . >/dev/null

echo "== Start the app and nginx"
sed -e "s|ghcr.io/luontola/upload-only:latest|$image|" \
    -e 's|"443:443"|"80:80"|' \
    -e '/certs:\/etc\/nginx\/certs/d' \
    -e 's|/etc/nginx/conf.d/upload-only.conf|/etc/nginx/conf.d/default.conf|' \
    deploy/compose.yaml >"$work/compose.yaml"
sed -e 's|listen 443 ssl;|listen 80;|' \
    -e '/http2 on;/d' \
    -e '/ssl_certificate/d' \
    deploy/nginx.conf >"$work/nginx.conf"
compose create --quiet-pull 2>/dev/null
compose cp config.example.json upload-only:/data/config.json
compose up -d --quiet-pull 2>/dev/null

base=http://localhost
for _ in $(seq 50); do
    curl -sf -o /dev/null "$base/" && break
    sleep 0.2
done

fail() {
    echo "FAIL: $*" >&2
    compose logs >&2
    exit 1
}

echo "== Upload a file in chunks"
cookies="$work/cookies"
curl -sf -c "$cookies" -o /dev/null "$base/me" || fail "GET /me"
size=40000000
head -c $size /dev/urandom >"$work/file.bin"
resp=$(curl -s -b "$cookies" -H "Origin: $base" -H "X-Forwarded-For: 1.2.3.4" -H "Content-Type: application/json" \
    -X POST "$base/api/sets" \
    -d "{\"page\":\"me\",\"form\":{\"name\":\"Deploy Test\",\"comments\":\"\"},\"files\":[{\"name\":\"file.bin\",\"size\":$size,\"lastModified\":0}]}")
id=$(echo "$resp" | python3 -c 'import json,sys; print(json.load(sys.stdin)["uploadId"])') || fail "create set: $resp"
chunk=$(echo "$resp" | python3 -c 'import json,sys; print(json.load(sys.stdin)["chunkSize"])')
offset=0
while [ "$offset" -lt "$size" ]; do
    resp=$(dd if="$work/file.bin" iflag=skip_bytes,count_bytes skip="$offset" count="$chunk" status=none |
        curl -s -b "$cookies" -H "Origin: $base" -H "Upload-Offset: $offset" -X PUT --data-binary @- "$base/api/sets/$id/files/0")
    offset=$(echo "$resp" | python3 -c 'import json,sys; print(json.load(sys.stdin)["offset"])') || fail "PUT at $offset: $resp"
done
want=$(md5sum "$work/file.bin" | cut -d' ' -f1)
got=$(echo "$resp" | python3 -c 'import json,sys; print(json.load(sys.stdin)["md5"])')
[ "$got" = "$want" ] || fail "MD5: got $got, want $want"
echo "OK: $size bytes in chunks of $chunk, MD5 $got"

echo "== Check the client IP in meta.json"
compose cp "upload-only:/data/$id/meta.json" "$work/meta.json"
ip=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["client"]["ip"])' "$work/meta.json")
case "$ip" in
    1.2.3.4) fail "the app trusted a fake X-Forwarded-For" ;;
    172.30.0.10) fail "the client IP is nginx's address: TRUSTED_PROXIES does not work" ;;
    "") fail "no client IP" ;;
esac
echo "OK: client IP $ip (not the fake 1.2.3.4, not nginx)"

echo "== Check the Origin check"
code=$(curl -s -o /dev/null -w '%{http_code}' -b "$cookies" -H "Origin: https://evil.example" -X POST "$base/api/sets" -d '{}')
[ "$code" = 403 ] || fail "a foreign Origin got $code, want 403"
echo "OK: a foreign Origin gets 403"

echo "All deployment checks passed."

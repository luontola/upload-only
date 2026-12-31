#!/usr/bin/env bash
# Starts the server at http://localhost:8080 (or LISTEN_ADDR), and restarts it when a file changes:
# Go and templ code, config.json, and the static files (they are embedded in the binary).
# The page reloads after each restart.
#
# A templ proxy listens at LISTEN_ADDR, and adds the reload script to the pages. The proxy stays
# up while "go run ." restarts behind it, at the next port on 127.0.0.1.
# If LISTEN_ADDR has no host (e.g. ":8080"), the proxy listens only on 127.0.0.1, so that other
# computers cannot connect to it. To allow them, set e.g. LISTEN_ADDR=0.0.0.0:8080.
# The script gives other arguments to templ.
set -euo pipefail
cd "$(dirname "$0")/.."

addr=${LISTEN_ADDR:-:8080}
host=${addr%:*}
port=${addr##*:}
app_port=$((port + 1))

# templ matches the watch patterns against the absolute path.
LISTEN_ADDR="127.0.0.1:$app_port" exec go tool templ generate -watch \
    -watch-pattern='(.+\.go$)|(.+\.templ$)|(.+_templ\.txt$)|(/config\.json$)|(/web/static/.+\.(css|js)$)' \
    -cmd='go run .' \
    -proxy="http://127.0.0.1:$app_port" \
    -proxybind="${host:-127.0.0.1}" \
    -proxyport="$port" \
    -open-browser=false \
    "$@"

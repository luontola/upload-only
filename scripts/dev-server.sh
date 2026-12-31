#!/usr/bin/env bash
# Starts the server with "go run .", and restarts it when a file changes: Go and templ code,
# config.json, and the static files (they are embedded in the binary).
# Open http://localhost:7331: that proxy reloads the page after each restart.
# The script gives other arguments to templ, e.g. -proxybind 0.0.0.0.
set -euo pipefail
cd "$(dirname "$0")/.."

# templ matches the watch patterns against the absolute path.
port=${LISTEN_ADDR:-:8080}
port=${port##*:}
exec go tool templ generate -watch \
    -watch-pattern='(.+\.go$)|(.+\.templ$)|(.+_templ\.txt$)|(/config\.json$)|(/web/static/.+\.(css|js)$)' \
    -cmd='go run .' \
    -proxy="http://localhost:$port" \
    -open-browser=false \
    "$@"

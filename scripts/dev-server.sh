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
#
# In the devvm VM, the VM gets no file events for the changes that are made on the host, so
# templ's watcher cannot see them. For this reason, this script looks for changes itself each
# second, and then touches a trigger file, which is the only file that templ watches.
set -euo pipefail
cd "$(dirname "$0")/.."

addr=${LISTEN_ADDR:-:8080}
host=${addr%:*}
port=${addr##*:}
app_port=$((port + 1))

trigger=tmp/dev-server.trigger
mkdir -p tmp
touch "$trigger"

# The paths, times and sizes of the files that the server uses. Not the generated *_templ.go
# files, because each restart generates them.
fingerprint() {
    find . \( -path ./.git -o -path ./.idea -o -path ./tmp -o -path ./e2e \) -prune -o -type f \( \
        \( -name '*.go' ! -name '*_test.go' ! -name '*_templ.go' \) -o -name '*.templ' \
        -o -path ./config.json -o -path './web/static/*' \) -printf '%p %T@ %s\n' |
        sort | md5sum
}

poll() {
    local last now
    last=$(fingerprint)
    while sleep 1; do
        now=$(fingerprint)
        if [[ $now != "$last" ]]; then
            last=$now
            touch "$trigger"
        fi
    done
}

poll &
poller=$!

# templ matches the watch patterns against the absolute path.
# For the command, templ sets TEMPL_DEV_MODE, with which the app reads the texts of the pages from
# files that only templ's watcher writes, and it does not see the changes made on the host.
# So the command generates the code and runs the app without it.
LISTEN_ADDR="127.0.0.1:$app_port" go tool templ generate -watch \
    -watch-pattern='/tmp/dev-server\.trigger$' \
    -cmd='go tool templ generate && env -u TEMPL_DEV_MODE -u TEMPL_DEV_MODE_WATCH_ROOT go run .' \
    -proxy="http://127.0.0.1:$app_port" \
    -proxybind="${host:-127.0.0.1}" \
    -proxyport="$port" \
    -open-browser=false \
    "$@" &
templ=$!

# The background jobs ignore Ctrl-C, so stop them when the script stops.
trap 'kill "$poller" "$templ" 2>/dev/null || true' EXIT
trap 'exit 130' INT TERM HUP
wait "$templ"

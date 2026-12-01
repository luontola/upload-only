#!/usr/bin/env bash
# Downloads the vendored JS/CSS dependencies at pinned versions and checks their SHA-256.
# Run this only when you upgrade a dependency. Commit the result.
# To upgrade: change the version, run the script, check the diff, and update the checksum.
set -euo pipefail
cd "$(dirname "$0")/.."

dest=web/static/vendor
mkdir -p "$dest"

fetch() {
    local url=$1 sha256=$2 out=$3
    local tmp
    tmp=$(mktemp)
    curl -sSfL -o "$tmp" "$url"
    if ! echo "$sha256  $tmp" | shasum -a 256 -c --status; then
        echo "Checksum mismatch: $url" >&2
        echo "  expected: $sha256" >&2
        echo "  actual:   $(shasum -a 256 "$tmp" | cut -d' ' -f1)" >&2
        rm -f "$tmp"
        exit 1
    fi
    mv "$tmp" "$out"
    chmod 644 "$out"
    echo "OK $out"
}

HTMX_VERSION=4.0.2
fetch "https://cdn.jsdelivr.net/npm/htmx.org@$HTMX_VERSION/dist/htmx.esm.js" \
    de983374dc39cdaa5e4d09638b3cb9953ee8e82406a824565b738aa4c3b32a83 \
    "$dest/htmx.esm.js"
fetch "https://cdn.jsdelivr.net/npm/htmx.org@$HTMX_VERSION/LICENSE" \
    d3d2456f76414f2456104660ebd65aff1c04cd7966b942bdabd63f3cdb316a38 \
    "$dest/htmx.LICENSE"

SIMPLECSS_VERSION=2.3.7
fetch "https://cdn.jsdelivr.net/npm/simpledotcss@$SIMPLECSS_VERSION/simple.css" \
    3f5f9335c0e6663f573da248630701839a01bc98d8382dd22aefb35544cea3d4 \
    "$dest/simple.css"
fetch "https://cdn.jsdelivr.net/npm/simpledotcss@$SIMPLECSS_VERSION/LICENSE" \
    1ef4fc06668c7a5158662e118b3c56ab8ef3cadfb69e6056a58c03c094e15290 \
    "$dest/simple.LICENSE"

cat > "$dest/VERSIONS" <<EOF
htmx.org $HTMX_VERSION (dist/htmx.esm.js)
simpledotcss $SIMPLECSS_VERSION (simple.css)
EOF

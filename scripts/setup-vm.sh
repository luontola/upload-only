#!/usr/bin/env bash
# Installs the e2e test browsers and their WebDriver servers in the devvm VM (Ubuntu, arm64 or x86_64).
# devvm runs this as postCreateCommand. You can run it again; it skips what is already installed.
# The VM's network allowlist must allow the hosts listed in docs/devvm.md.
set -euo pipefail

CHROME_VERSION=158.0.8127.88
GECKODRIVER_VERSION=0.37.1

case "$(uname -m)" in
    aarch64)
        CFT_PLATFORM=linux-arm64
        CHROME_SHA256=91669b5de79af808d498037dd974e4b09461776a1b5240b3bb656abd17e5d3ab
        CHROMEDRIVER_SHA256=bfcf7b1276b47526ad01dde04c2768d818e7c2bdee383251df12b92d7dd03d24
        GECKODRIVER_PLATFORM=linux-aarch64
        GECKODRIVER_SHA256=8fd90b951422fbad5b56539fb344dff66eb3f986d615d8d6fde9f1f62dad610c
        ;;
    *)
        echo "Unsupported architecture: $(uname -m). Add its checksums to $0." >&2
        exit 1
        ;;
esac

MOZILLA_KEY_SHA256=3ecc63922b7795eb23fdc449ff9396f9114cb3cf186d6f5b53ad4cc3ebfbb11f

OPT=/opt/e2e-browsers
BIN=/usr/local/bin

download() {
    local url=$1 sha256=$2 out=$3
    curl -sSfL -o "$out" "$url"
    if ! echo "$sha256  $out" | sha256sum -c --status; then
        echo "Checksum mismatch: $url" >&2
        echo "  expected: $sha256" >&2
        echo "  actual:   $(sha256sum "$out" | cut -d' ' -f1)" >&2
        exit 1
    fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

sudo apt-get update -qq
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq unzip curl ca-certificates fonts-liberation >/dev/null

# --- Firefox (Mozilla's apt repo; Ubuntu's own Firefox is a snap, and devvm has no snapd) ---
if ! dpkg -s firefox 2>/dev/null | grep -q '^Version: [0-9]'; then
    echo "Installing Firefox"
    download https://packages.mozilla.org/apt/repo-signing-key.gpg "$MOZILLA_KEY_SHA256" "$tmp/mozilla.asc"
    sudo install -d -m 0755 /etc/apt/keyrings
    sudo install -m 0644 "$tmp/mozilla.asc" /etc/apt/keyrings/packages.mozilla.org.asc
    echo "deb [signed-by=/etc/apt/keyrings/packages.mozilla.org.asc] https://packages.mozilla.org/apt mozilla main" |
        sudo tee /etc/apt/sources.list.d/mozilla.list >/dev/null
    # Prefer Mozilla's deb over Ubuntu's snap transition package.
    printf 'Package: *\nPin: origin packages.mozilla.org\nPin-Priority: 1000\n' |
        sudo tee /etc/apt/preferences.d/mozilla >/dev/null
    sudo apt-get update -qq
    sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq firefox >/dev/null
fi

# --- geckodriver ---
if [[ "$("$BIN/geckodriver" --version 2>/dev/null | head -1)" != "geckodriver $GECKODRIVER_VERSION"* ]]; then
    echo "Installing geckodriver $GECKODRIVER_VERSION"
    download "https://github.com/mozilla/geckodriver/releases/download/v$GECKODRIVER_VERSION/geckodriver-v$GECKODRIVER_VERSION-$GECKODRIVER_PLATFORM.tar.gz" \
        "$GECKODRIVER_SHA256" "$tmp/geckodriver.tar.gz"
    tar -xzf "$tmp/geckodriver.tar.gz" -C "$tmp"
    sudo install -m 0755 "$tmp/geckodriver" "$BIN/geckodriver"
fi

# --- Chrome for Testing + chromedriver ---
chrome_dir="$OPT/chrome-$CHROME_VERSION"
if [[ ! -x "$chrome_dir/chrome-$CFT_PLATFORM/chrome" ]]; then
    echo "Installing Chrome for Testing $CHROME_VERSION"
    cft=https://storage.googleapis.com/chrome-for-testing-public/$CHROME_VERSION/$CFT_PLATFORM
    download "$cft/chrome-$CFT_PLATFORM.zip" "$CHROME_SHA256" "$tmp/chrome.zip"
    download "$cft/chromedriver-$CFT_PLATFORM.zip" "$CHROMEDRIVER_SHA256" "$tmp/chromedriver.zip"
    sudo rm -rf "$OPT"/chrome-*
    sudo mkdir -p "$chrome_dir"
    sudo unzip -q "$tmp/chrome.zip" -d "$chrome_dir"
    sudo unzip -q "$tmp/chromedriver.zip" -d "$chrome_dir"
fi
sudo chmod -R a+rX "$chrome_dir"
# Install Chrome's shared library dependencies. deb.deps uses Debian dependency syntax
# (alternatives, versions), which 'apt-get satisfy' understands, including virtual packages
# such as libasound2 -> libasound2t64.
deps=$(grep -v '^[[:space:]]*$' "$chrome_dir/chrome-$CFT_PLATFORM/deb.deps" | paste -sd, -)
sudo DEBIAN_FRONTEND=noninteractive apt-get satisfy -y -qq "$deps" >/dev/null
sudo ln -sf "$chrome_dir/chrome-$CFT_PLATFORM/chrome" "$BIN/chrome"
sudo ln -sf "$chrome_dir/chromedriver-$CFT_PLATFORM/chromedriver" "$BIN/chromedriver"

echo
echo "Installed:"
firefox --version
geckodriver --version | head -1
chrome --version
chromedriver --version

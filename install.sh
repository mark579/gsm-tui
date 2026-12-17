#!/bin/sh
# Install the reviewed release for the current user. Update the version and
# all four digests together when publishing a new release.
set -eu

fail() {
    echo "gsm: $*" >&2
    exit 1
}

version=v1.0.0-rc.1
platform="$(uname -s)/$(uname -m)"
case "$platform" in
    Linux/x86_64|Linux/amd64)
        target=linux_amd64
        sha=9f0f6664cc6ac1aa44a23d50a794c523ed851237776eca624108796bb00a3168 ;;
    Linux/aarch64|Linux/arm64)
        target=linux_arm64
        sha=8b52ddbfa0d407805ce68f7bf92bfe727c2c9df72b3b5f4b4d1e05f6a6272cf4 ;;
    Darwin/x86_64)
        target=darwin_amd64
        sha=fa7f8855f78d0d249643ac2e9a855da3cc4a1a03ac26f1ba479e247e27b9e8e8 ;;
    Darwin/arm64)
        target=darwin_arm64
        sha=975acb572b75d8c74618e06afbaf5b5011665258ef2efc90c2afe9be914156bf ;;
    *) fail "unsupported platform $platform" ;;
esac

# Stage beside the destination so replacement is a single rename.
bin="${HOME:?Set HOME before installing}/.local/bin"
mkdir -p "$bin"
[ ! -d "$bin/gsm" ] || fail "$bin/gsm is a directory"
work=$(mktemp -d "$bin/.gsm.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

archive="gsm_${version}_${target}.tar.gz"
url="https://github.com/mark579/gsm-tui/releases/download/$version/$archive"
echo "Downloading $archive"
curl -q -fsSL --proto '=https' -o "$work/archive" "$url"

if command -v sha256sum >/dev/null 2>&1; then
    digest=$(sha256sum < "$work/archive")
elif command -v shasum >/dev/null 2>&1; then
    digest=$(shasum -a 256 < "$work/archive")
else
    fail "install sha256sum or shasum to verify the download"
fi
[ "${digest%% *}" = "$sha" ] || fail "SHA-256 mismatch for $archive"

tar -xzf "$work/archive" -C "$work" gsm
[ -f "$work/gsm" ] && [ ! -L "$work/gsm" ] || fail "expected a regular gsm file"
chmod 755 "$work/gsm"
mv -f "$work/gsm" "$bin/gsm"
echo "Installed gsm $version at $bin/gsm"
case ":$PATH:" in
    *":$bin:"*) ;;
    *) echo 'Add this line to your shell profile and run it in this terminal'
       echo 'export PATH="$HOME/.local/bin:$PATH"' ;;
esac
echo "Try $bin/gsm --demo"

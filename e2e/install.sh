#!/bin/sh
# Exercise install.sh offline with a synthetic archive and isolated home.
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/test home" PATH="$tmp:$PATH"
bin="$HOME/.local/bin"

cat > "$tmp/uname" <<'SH'
#!/bin/sh
case "$1" in
    -s) echo "$os" ;;
    -m) echo "$arch" ;;
esac
SH
cat > "$tmp/curl" <<'SH'
#!/bin/sh
set -eu
while [ "$1" != -o ]; do shift; done
case "$3" in
    https://github.com/mark579/gsm-tui/releases/download/*/gsm_*_"$target".tar.gz) ;;
    *) exit 1 ;;
esac
cp "$HOME/../fixture.tar.gz" "$2"
SH
chmod +x "$tmp/uname" "$tmp/curl"
echo 'sample executable' > "$tmp/gsm"
tar -czf "$tmp/fixture.tar.gz" -C "$tmp" gsm
if command -v sha256sum >/dev/null; then
    digest=$(sha256sum < "$tmp/fixture.tar.gz")
else
    digest=$(shasum -a 256 < "$tmp/fixture.tar.gz")
fi
sed "s/sha=[a-f0-9]*/sha=${digest%% *}/" install.sh > "$tmp/install.sh"

check_target() {
    export os="$1" arch="$2" target="$3"
    sh "$tmp/install.sh" >/dev/null
    test -x "$bin/gsm"
    cmp "$tmp/gsm" "$bin/gsm"
}
check_target Linux x86_64 linux_amd64
echo 'old installation' > "$bin/gsm"
check_target Linux aarch64 linux_arm64
check_target Darwin x86_64 darwin_amd64
check_target Darwin arm64 darwin_arm64

check_failure() {
    if sh "$tmp/install.sh" >"$tmp/log" 2>&1; then
        echo "expected installation to fail" >&2
        exit 1
    fi
    cmp "$tmp/gsm" "$bin/gsm"
    test "$(ls -A "$bin")" = gsm
}
arch=unsupported
check_failure
grep -q 'unsupported platform' "$tmp/log"
arch=arm64
echo 'damaged download' >> "$tmp/fixture.tar.gz"
check_failure
grep -q 'SHA-256 mismatch' "$tmp/log"
rm "$tmp/fixture.tar.gz"
check_failure

#!/bin/sh
# Compile before isolation so module downloads cannot affect the result.
set -eu
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
go build -o "$dir/gsm-tui" .
go test -c -tags=e2e -o "$dir/demo.test" ./e2e

# Hosted Ubuntu runners can restrict unprivileged user namespaces. In that
# case create only the network namespace as root and drop privileges before
# running the test binary. Never request sudo on developer machines.
if [ "${GITHUB_ACTIONS:-}" = true ]; then
    set -- sudo -n /usr/bin/unshare --net --setgid="$(id -g)" --setuid="$(id -u)"
else
    set -- unshare --user --map-root-user --net
fi
"$@" "$(command -v env)" PATH="$PATH" GSM_OFFLINE_BIN="$dir/gsm-tui" "$dir/demo.test" -test.v -test.parallel=3 -test.timeout=90s

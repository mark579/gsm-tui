#!/bin/sh
# Exercise the real depguard config against a throwaway module.
set -eu
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cp .golangci.yml "$dir/"
cd "$dir"
printf 'module example.org/check\n' > go.mod
mkdir -p internal/gsm internal/ui
printf 'package gsm\nimport _ "net"\n' > internal/gsm/client.go
printf 'package ui\nimport _ "fmt"\n' > internal/ui/view.go
golangci-lint run --enable-only depguard ./...
printf 'package ui\nimport _ "net/http"\n' > internal/ui/view.go
if golangci-lint run --enable-only depguard ./... > result 2>&1; then
    echo 'Expected depguard to reject net/http outside internal/gsm' >&2
    exit 1
fi
grep -q 'net/http.*depguard' result || { cat result >&2; exit 1; }

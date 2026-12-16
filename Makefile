# Works with or without Nix: inside `nix develop` (or direnv) every tool is
# provided; otherwise install Go, golangci-lint v2 and govulncheck yourself.

.PHONY: check build run fmt lint test vuln tidy-check

# Everything CI runs except vuln, which is a separate job.
check: tidy-check lint test

build:
	go build -o bin/gsm-tui .

run:
	go run . $(ARGS)

fmt:
	golangci-lint fmt ./...

lint:
	golangci-lint run ./...

test:
	go test -race ./...

vuln:
	govulncheck ./...

tidy-check:
	go mod tidy -diff

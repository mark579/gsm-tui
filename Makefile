# Works with or without Nix: inside `nix develop` (or direnv) every tool is
# provided; otherwise install tmux, Go, golangci-lint v2 and govulncheck yourself.

.PHONY: offline e2e demo check build run fmt lint test vuln tidy-check

# Local checks. CI also runs offline tests, the package build and the dependency check.
check: tidy-check lint test e2e

build:
	go build -o bin/gsm .

demo:
	go run . --demo

run:
	go run . $(ARGS)

fmt:
	golangci-lint fmt ./...

lint:
	golangci-lint run --build-tags=e2e ./...
	sh e2e/check-imports.sh

test:
	sh e2e/install.sh
	go test -race -count=1 ./...

e2e:
	go test -tags=e2e -count=1 -timeout=90s ./e2e

offline:
	sh e2e/offline.sh

vuln:
	govulncheck ./...

tidy-check:
	go mod tidy -diff

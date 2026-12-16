# gsm-tui

Terminal UI for Google Secret Manager across environments. DESIGN.md is the spec:
read it before changing behaviour. Its safety rules are requirements.

## Toolchain

Go is not installed globally. Everything runs through the Nix flake (direnv loads it
via `.envrc`; otherwise prefix commands with `nix develop path:. -c`):

- `make check`: tidy check, lint, race tests. Run before every commit; CI runs the same.
- `make fmt`, `make test`, `make lint`, `make vuln`, `make build`
- One test: `go test -race -run TestName ./internal/ui`

The Makefile must keep working without Nix (plain `go`, `golangci-lint`, `govulncheck`
on PATH). New tools go into the flake devShell from nixpkgs: never `go install`
globally, never add `tool` directives to go.mod. When go.sum changes, update
`vendorHash` in flake.nix (instructions are next to it) and check `nix build path:.`.

## Layout

- `main.go`: flag parsing and wiring only.
- `internal/config`: TOML config. Unknown keys are errors.
- `internal/gsm`: the only package that talks to Secret Manager. `Client` interface,
  `GCP` real implementation, `Fake` in-memory implementation. Every new `Client`
  method needs both, plus tests. The interface lives here, next to the shared fake,
  on purpose.
- `internal/values`: pure logic over secret values (display sanitising, equality
  grouping, dotenv/JSON keys). Its errors never quote input.
- `internal/clipboard`: platform clipboard tools; values go over stdin, never argv.
- `internal/ui`: Bubble Tea v2 model. Depends on `gsm.Client` and the `ui.Clipboard`
  interface, never on concrete implementations. Only the Reveal screen and the Add
  version review keep a value in the model (zeroed on close); other value reads and
  copies (Promote, Roll back) happen inside the `tea.Cmd` and return only results
  (hashes, groups, key names, new versions).
- `internal/editor`: `$EDITOR` sessions on a `/dev/shm` temp file (0600, always
  removed); hardening flags for vi/vim/nvim.

## Go conventions

- Formatting is gofumpt + goimports (local prefix `github.com/mark579/gsm-tui`), via
  `make fmt`. Don't hand-format.
- Wrap errors with context: `fmt.Errorf("list secrets in %s: %w", project, err)`.
  Check with `errors.Is`/`errors.As` (or `status.Code` for gRPC), never by string.
  Error strings are lowercase with no trailing punctuation.
- `context.Context` is the first parameter of anything doing I/O; never store it.
- Accept interfaces, return concrete types. Don't add new interfaces without a second
  implementation or a test need.
- API calls run inside `tea.Cmd`s. Never block in `Update` or `View`. `Init` has a value
  receiver: set up state in `New`, not `Init`.
- Bounded concurrency with `errgroup.SetLimit`; goroutines must honour ctx.
- Inject time and clients. No globals, no `init()` side effects.
- Doc comment on every package and exported identifier.
- Tests: table-driven with `t.Run`, use `gsm.Fake`, no mocking libraries, no network.
  New behaviour ships with a test.
- No new dependency without a stated reason. `//nolint` only with a specific linter
  and an explanation.
- For UI changes, also run the real binary (e.g. in tmux) — unit tests have missed
  startup bugs before.

## Safety rules (from DESIGN.md)

- Secret values never reach disk, logs, stderr, panics, error messages, or test
  fixtures on disk. Never put a value in `fmt.Errorf` or `%v` of a struct holding one.
- The grid uses list calls only; it never reads a value.
- Revealed values are cleared on navigation and on exit; the UI uses the alternate screen.
- Editor temp files: memory-backed fs (`/dev/shm`), mode 0600, removed on every exit path.
- Writes to `protected` environments require typing the secret name.
- Auth is the user's ADC only. No credential files, key flags, or key env vars.
- A permission error in one cell or column must not end the session.
- Don't shell out to `gcloud`. No destroy-version feature.

## Workflow

- Work on per-phase branches (`phase-1.1`, `phase-2`, ...). Merge to `main` only by
  PR with CI green. Never commit or push to `main` directly.
- Stay within the current phase in DESIGN.md; ask before pulling in later-phase work.
- Commits: imperative subject of 72 characters or fewer; body explains why.
- Remote: github.com/mark579/gsm-tui (personal, MIT). Push only when asked.
- No company, client, or employer names in code, docs, or examples. Use `example-dev`.

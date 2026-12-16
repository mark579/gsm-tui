# gsm-tui

Compare Google Secret Manager projects side by side in your terminal. Spot missing secrets, inspect version history, and promote a value between environments. The grid lists metadata without reading secret values.

```text
  NAME            dev       staging     prod *
  api-key         v2  3d    v2  3d      v2  3d
● smtp-password   v1  2d    missing     missing
● worker-token    missing   v1  9d      disabled
```

## Try it without a Google account

From the repository root, run `go run . --demo` or use Nix.

```sh
nix develop path:. -c make demo
```

Look for **DEMO** on every screen. The demo uses an in-memory Secret Manager emulator, skips your config and Google credentials, and resets on exit. Your editor and clipboard are real, so use sample values only.

Try selecting `smtp-password` in dev. Press `p`, choose prod, and press Enter. Type `smtp-password`, then press Tab and Enter to confirm. Press Esc to cancel instead.

## Connect your projects

Set up Google Application Default Credentials and save your project IDs (one environment per project) in `~/.config/gsm-tui/config.toml` (or pass `--config <path>`).

```toml
[[env]]
name = "dev"
project = "example-dev"

[[env]]
name = "prod"
project = "example-prod"
protected = true
```

Start with `go run . --readonly`. This blocks writes but still allows reading and copying values your account can access. Omit `--readonly` to enable writes. Every write starts with Cancel selected. Protected environments also require the exact secret name.

| Keys | Action |
| --- | --- |
| Arrows or `hjkl` | Move between secrets and projects |
| `/` · `!` · `r` | Filter · show gaps · refresh |
| `v` · `c` | Open masked value (press `v` again to reveal) · copy |
| `=` · `d` | Compare values · diff dotenv or JSON keys |
| `a` · `p` | Add a version in your editor · promote |
| Enter | Open versions, then `b` to roll back or `x` to disable |
| `?` · Esc · `q` | Help · back · quit |

**Before editing**, check your editor plugins and backups. Add version opens a temporary file in `/dev/shm` using `$VISUAL`, `$EDITOR`, or `vi`. The grid shows the newest enabled version. Google's `latest` alias points to the newest created version, even when disabled.

**Clipboard cleanup is best effort.** After 30 seconds or on normal quit, the app compares the current entry with the copied value by hash. A different entry is left alone. If the helper cannot read or clear the clipboard, the app reports that cleanup is unverified. Reading and clearing are separate operations. Forced termination can prevent cleanup, and clearing cannot recall copies in clipboard history or synced devices.

## Development

Run `nix develop path:.`, then `make check` for lint, race tests, and terminal tests. Use `make e2e` for just the demo workflows in private tmux sessions. These tests do not cover Google IAM or organization policies. See [DESIGN.md](DESIGN.md) for details.

### Verify the offline demo

On Linux with user namespaces and tracing enabled, run `nix develop path:. -c make offline`. The build may download dependencies. The terminal tests then run in a fresh network namespace with a scripted editor and clipboard. CI runs the same tests on Ubuntu.

The suite checks two things independently. The demo must complete all demo workflows offline. It must also avoid IPv4 and IPv6 socket attempts, including failed ones. `strace` follows the demo and test helpers. A separate control opens a UDP socket without sending data to verify detection.

`make lint` checks direct imports of Go networking and Google client packages outside `internal/gsm` and tests the rule. It excludes test files and cannot constrain transitive dependencies or external programs. These checks do not establish where the live client or your own editor connects.

### Dependency maintenance

The maintainer reviews weekly Dependabot and Nix update PRs and the scheduled CI results. Before merging, verify that `check`, `package`, and `vuln` all passed for the latest commit. Maintainers enforce this manually while `main` is unprotected. A failed scan, including a tool error, fails CI.

Track any temporary exception in a maintainer-approved issue with its scope, reason, owner and expiry date. Remove it by that date or when the fix is available, whichever comes first.

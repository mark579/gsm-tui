# gsm-tui

**Compare Google Secret Manager projects side by side in your terminal.** Spot missing secrets and inspect version history without reading secret values. When you're ready, promote a version to another environment.

[Install](#install) · [Try the demo](#try-the-demo) · [Connect your projects](#connect-your-projects) · [Keyboard shortcuts](#keyboard-shortcuts) · [Development](#development)

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="docs/grid.png">
  <img src="docs/demo.gif" alt="Demo grid comparing five secrets across dev, staging, and prod. The app-config values differ across all three projects, and prod is missing the DEBUG key.">
</picture>

## Install

On Linux or macOS (x86-64 or ARM64), download the [installer](install.sh), inspect it, then run it.

```sh
curl -q -fsSLO https://raw.githubusercontent.com/mark579/gsm-tui/main/install.sh
sh install.sh
```

The script checks the archive against a pinned SHA-256 digest and installs **v1.0.0-rc.1** in `~/.local/bin/gsm` without sudo. Follow the printed PATH instructions if needed. To upgrade, repeat both commands. This replaces the existing `gsm` at that path.

This pre-release is unsigned. The macOS builds are unnotarized.

<details>
<summary>Manual download, Nix or source build</summary>

Download **one archive** and [SHA256SUMS](https://github.com/mark579/gsm-tui/releases/download/v1.0.0-rc.1/SHA256SUMS) into an empty directory.

| Platform | Intel or AMD (x86-64) | ARM64 |
| --- | --- | --- |
| Linux | [amd64](https://github.com/mark579/gsm-tui/releases/download/v1.0.0-rc.1/gsm_v1.0.0-rc.1_linux_amd64.tar.gz) | [arm64](https://github.com/mark579/gsm-tui/releases/download/v1.0.0-rc.1/gsm_v1.0.0-rc.1_linux_arm64.tar.gz) |
| macOS | [Intel](https://github.com/mark579/gsm-tui/releases/download/v1.0.0-rc.1/gsm_v1.0.0-rc.1_darwin_amd64.tar.gz) | [Apple silicon](https://github.com/mark579/gsm-tui/releases/download/v1.0.0-rc.1/gsm_v1.0.0-rc.1_darwin_arm64.tar.gz) |

In that directory, verify the download and install `gsm` for your user. This replaces any existing `~/.local/bin/gsm`.

```sh
(
  set -e
  archive=$(echo gsm_*.tar.gz)
  if command -v sha256sum >/dev/null; then
    grep -F "  $archive" SHA256SUMS | sha256sum -c -
  else
    grep -F "  $archive" SHA256SUMS | shasum -a 256 -c -
  fi
  tar -xzf "$archive" gsm
  mkdir -p "$HOME/.local/bin"
  install -m 755 gsm "$HOME/.local/bin/gsm"
)
export PATH="$HOME/.local/bin:$PATH"
```

If needed, add the `export` line to your shell profile for future sessions. To build from source, run `make build` in the repository and use `./bin/gsm`.

To try the demo with Nix without installing, run `nix run github:mark579/gsm-tui/v1.0.0-rc.1 -- --demo`.

</details>

## Try the demo

No Google account or configuration needed.

```sh
gsm --demo
```

From a checkout with Nix, run `nix develop path:. -c make demo`.

**Do matching version numbers mean matching values?**

1. Press <kbd>j</kbd> to move down to `app-config`. All three projects show `v1`.
2. Press <kbd>=</kbd> to compare. All three values differ. The comparison reads them in memory without displaying them.
3. Press <kbd>Esc</kbd> then <kbd>d</kbd> to compare key names. Prod has `ENV` and `PORT` but lacks `DEBUG`.

Look for **DEMO** on every screen. The in-memory emulator skips your config and Google credentials and resets on exit. Your editor and clipboard are real, so use sample values only.

<details>
<summary>Promoting a secret to prod (screenshot)</summary>

![Promotion review showing that gsm-tui will create smtp-password in demo-prod from dev v1. Cancel is selected and Confirm is disabled.](docs/promotion.png)

**To try this in your terminal**, run `gsm --demo` or press <kbd>Esc</kbd> to return to the demo grid.

1. Select `smtp-password` in dev. Press <kbd>p</kbd>, choose `prod *`, and press <kbd>Enter</kbd> to open the review shown above.
2. Press <kbd>Esc</kbd> to cancel, or type `smtp-password` and press <kbd>Tab</kbd> then <kbd>Enter</kbd> to confirm. If you confirm, `v1` appears in prod.

</details>

## Connect your projects

See the [security guide](SECURITY.md) for permissions, local copies and how to verify reads.

Set up Google Application Default Credentials. Save one `[[env]]` entry per project in `~/.config/gsm-tui/config.toml`, replacing the example project IDs with your own. The order sets the grid columns.

```toml
[[env]]
name = "dev"
project = "example-dev"

[[env]]
name = "prod"
project = "example-prod"
protected = true
```

Start in **read-only mode** to block writes. You can still read and copy values your account can access.

```sh
gsm --readonly
```

To use a different config file, pass `--config <path>`. Omit `--readonly` to enable writes. Every write starts with **Cancel** selected. Protected environments (`*`) also require typing the exact secret name.

## Keyboard shortcuts

Each cell shows the **newest enabled version** and its age. Google's `latest` alias points to the newest created version, even when disabled. A dot (`●`) marks a row where at least one project lacks the secret or has no enabled version.

| Keys | Action |
| --- | --- |
| Arrows or `hjkl` | Move between secrets and projects |
| `/` · `!` · `r` | Filter by name · toggle gaps only · refresh |
| `=` | Compare values across projects without displaying them |
| `d` | Compare key names in dotenv or JSON secrets |
| `v` · `c` | Open a masked value (`v` again to reveal) · copy |
| `a` · `p` | Add a version in your editor · promote to another project |
| Enter | Open version history, then `b` to roll back or `x` to disable |
| `?` · Esc · `q` | Help · back · quit |

**Before editing**, check your editor plugins and backups. Adding a version requires a memory-backed `/dev/shm`. gsm-tui opens a temporary file there using `$VISUAL`, `$EDITOR`, or `vi`.

**Clipboard cleanup is best effort.** After 30 seconds or on normal quit, the app compares the current entry with the copied value by hash. A different entry is left alone. If the helper cannot read or clear the clipboard, the app reports that cleanup is unverified. Reading and clearing are separate operations. Forced termination can prevent cleanup, and clearing cannot recall copies in clipboard history or synced devices.

## Development

Run `nix develop path:.`, then `make check` for lint, race tests, and terminal tests. Use `make e2e` for just the demo workflows in private tmux sessions. These tests do not cover Google IAM or organization policies. See [DESIGN.md](DESIGN.md) for details.

<details>
<summary>Offline verification and dependency maintenance</summary>

### Verify the offline demo

On Linux with user namespaces and tracing enabled, run `nix develop path:. -c make offline`. The build may download dependencies. The terminal tests then run in a fresh network namespace with a scripted editor and clipboard. CI runs the same tests on Ubuntu.

The suite checks two things independently. The demo must complete all demo workflows offline. It must also avoid IPv4 and IPv6 socket attempts, including failed ones. `strace` follows the demo and test helpers. A separate control opens a UDP socket without sending data to verify detection.

`make lint` checks direct imports of Go networking and Google client packages outside `internal/gsm` and tests the rule. It excludes test files and cannot constrain transitive dependencies or external programs. These checks do not establish where the live client or your own editor connects.

### Dependency maintenance

The maintainer reviews weekly Dependabot and Nix update PRs and the scheduled CI results. Before merging, verify that `check`, `package`, and `vuln` all passed for the latest commit. Maintainers enforce this manually while `main` is unprotected. A failed scan, including a tool error, fails CI.

Track any temporary exception in a maintainer-approved issue with its scope, reason, owner and expiry date. Remove it by that date or when the fix is available, whichever comes first.

</details>

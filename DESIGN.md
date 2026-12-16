# gsm-tui — design

Status: design settled for v1; the former open questions are answered under
**Decisions**.

## Try it locally

Run `make demo` (or `nix develop path:. -c make demo`). Look for **DEMO** on
every screen. The equivalent binary flag is `--demo`, which also works with
`--readonly`. Without `--demo` the app uses your configured projects.

The Google client sends its six Secret Manager RPCs to an in-process gRPC
server. Demo mode skips the user config and Google credentials. It opens no
network port, and each launch starts with fresh data. The editor and clipboard
still use local programs, so stick to sample values. This does not test cloud
permissions, organization policies or service availability.

- Promote `smtp-password` from dev to protected prod with `p`. Type the name,
  press Tab, then Enter to create it.
- Select `api-key` and press `a` to edit, or Enter to try disabling v2 with
  `x` and rolling back to v1 with `b`.
- Compare `shared-token`, diff the keys of `app-config`, or inspect
  `worker-token` in staging to see a disabled newest version.

## Problem

Teams that run the same app in several environments (here: dev, staging, prod) keep their
secrets in Google Secret Manager, one GCP project per environment. The console and `gcloud`
show one project at a time, so the questions people actually ask are slow to answer:

- Does this secret exist in every environment?
- Which environment got the new value and which did not?
- How old is the value in prod?

The usual failure is a secret added or rotated in dev and forgotten in staging or prod.

## Goal

A terminal UI that shows every secret across all environments in one grid and makes each
gap quick to fix, without weakening the access controls Secret Manager already has.

Not goals for v1: managing IAM, deleting secret containers, creating them other than
through Promote, talking to GKE, or supporting secret stores other than Google Secret
Manager.

## Core model

- An **environment** is a named GCP project. The list comes from a config file.
- A **secret** is identified by its name. The same name in two projects is the same row.
- A **cell** is one secret in one environment: missing, or its latest enabled version
  number and that version's creation time.

## Main view

```
 NAME                    dev          staging      prod
 alchemer-api-key        v4  12d      v3  40d      v3  41d
 sftp-host-key           v1  210d     v1  210d     —  missing
 teams-bot-secret        v7  2d       v6  9d       v6  9d
```

- Rows sort by name; `/` filters by substring.
- A row is flagged when a secret is missing from at least one environment.
- The grid is built from list calls only. It never reads a secret value.
- Each environment loads independently. A project the user cannot list shows an error in
  its column header and the other columns still render.

## Interface conventions

Decided 2026-12-15 after a survey of lazygit, k9s, gh-dash, posting, harlequin and
others. Direction: a minimal full-width grid (the k9s drill-down model), not panes.

- **Layout.** One borderless grid under a title line (`gsm-tui`, secret and gap
  counts, active filter). Details open as full-screen or overlay views with `enter`
  or an action key and close with `esc`. A toggleable detail panel (`p`, gh-dash
  style) may come in Phase 2, hidden on narrow terminals.
- **Columns.** NAME stays fixed; environment columns scroll sideways when they do
  not fit, with `‹`/`›` at the edges. Each cell shows the version on the left and a
  faint, right-aligned age.
- **Selection.** The selected cell has a blue background and the row name turns
  bold. Without colour support, reverse video instead.
- **Colour.** The 16 standard terminal colours only, so the user's theme (light or
  dark) decides the exact shades. No Nerd Font icons; only common Unicode glyphs.
  Colour is never the only signal: gaps carry `●` and the word "missing".
- **Protected environments** have a marked, coloured header.
- **Keys.** Arrows and `hjkl`, `/` filter, `!` gaps only, `?` full help, `esc` back
  or clear (never quit), `q` quit, `ctrl+c` quit from anywhere, `r` refresh. The
  footer shows only the keys that apply right now.
- **Feedback.** A spinner in each loading column header. Errors stay in the header
  or cell; the status line shows the full error for the selected column or cell.
  Short-lived messages (e.g. the copy countdown) use the same status line and clear
  themselves. A `7/9` position indicator sits at its right.
- **Later phases.** Reveal opens an overlay that closes on any key and drops the
  value. Writes go through a review screen naming environment, project, secret and
  "create" vs "add version"; Cancel is the default; protected environments need the
  typed secret name. Never: values in the grid or any preview, `esc` that quits,
  single-key y/N for writes to protected environments.

## Actions (v1)

All actions apply to the selected cell.

| Action | Behaviour |
|---|---|
| Reveal | Fetch and show the latest value, masked until requested, hidden again on any navigation. |
| Copy | Put the value on the clipboard and clear the clipboard after 30 seconds. |
| Add version | Open `$EDITOR` on a temp file, add the saved contents as a new version. |
| Promote | Add the selected cell's value as a new version in another environment. If the secret does not exist there, create it first (automatic replication, no labels). The confirmation screen says when it will create the secret. |
| Versions | List versions of the cell with state and creation time. |
| Roll back | Re-add an older version's payload as a new version. |
| Disable | Disable a specific version. |
| Compare values | For the selected row, report which environments hold identical values. Never shows values. |
| Diff keys | For the selected row, parse each environment's value as dotenv or JSON and show which key names each has. Never shows values. |

Secret Manager's "latest" alias points to the newest created version, even if
disabled. The grid shows the newest enabled version. Roll back copies the selected
payload into a new version so readers using "latest" can access it again.

Destroying versions is deliberately absent from v1; it is irreversible.

## Safety rules

These are requirements, not preferences.

- Values are never written to disk, logs, or terminal scrollback. The UI runs in the
  alternate screen and clears revealed values on exit.
- The editor temp file lives on a memory-backed filesystem (`/dev/shm` on Linux), is
  created mode 0600, and is removed when the editor exits, including on error.
- Any write to an environment marked `protected` in config requires typing the secret
  name to confirm.
- Authentication is the user's own Application Default Credentials. The tool holds no
  credentials of its own, so IAM remains the real gate and audit logs name a person.
- A permission error on one cell is shown in that cell and does not end the session.

## Configuration

One file, `~/.config/gsm-tui/config.toml`, overridable with `--config`:

```toml
[[env]]
name = "dev"
project = "example-dev"

[[env]]
name = "staging"
project = "example-staging"

[[env]]
name = "prod"
project = "example-prod"
protected = true
```

Column order follows file order. Environment names and project IDs must each be unique.

## Stack

- Go, with [Bubble Tea](https://github.com/charmbracelet/bubbletea) for the UI loop,
  Bubbles for the table and inputs, Lip Gloss for layout.
- `cloud.google.com/go/secretmanager` for all API access. Do not shell out to `gcloud`;
  it costs about a second per call.
- API calls run as Bubble Tea commands so the UI stays responsive while projects load.
- Ship as a single binary. Go is not installed globally on the author's machine, so the
  repo needs a Nix flake that provides the toolchain.

Keep the Secret Manager access behind one small package with an in-memory fake, so the
UI and the promote/rollback logic can be tested without a GCP project.

## Phases

Agreed 2026-12-15. Ordered by risk: each phase touches more sensitive operations than the last, and
each one ends with something usable on its own.

**Phase 1 — Read-only grid.** Nix flake, config loading, the Secret Manager package
(interface, real client, in-memory fake) limited to list calls, and the main view:
per-environment loading, error in the column header, flagged rows, sort, `/` filter.
Never reads a value. Done when it answers "does this secret exist everywhere, and how old
is each value" against real projects.

**Phase 1.1 — Interface polish.** The grid adopts the interface conventions above:
title line, selection, gap marker, header spinners, protected marker, context key
hints and `?` help, status line, fixed NAME column with sideways scrolling, gaps-only
toggle.

**Phase 2 — Reading values.** Reveal, Copy (with clipboard clearing), Versions list,
Compare values, Diff keys. Still no writes. This is where the value-handling safety
rules (alternate screen, clearing on navigation and exit, no logging) get exercised.

Phase 2 details (decided 2026-12-15):

- Value-reading actions fetch the exact version the cell shows (`vN`), not "latest",
  so what is on screen is what gets read.
- **Reveal, Versions, Compare values, Diff keys** are full-screen views with a
  breadcrumb title (`gsm-tui › name › env vN`); `esc` returns to the grid.
- **Reveal** opens masked (`••••••••`, fixed length so the length does not leak);
  `v` shows the value, arrow keys scroll it, any other key closes the view and drops
  the value. Control characters in a value are replaced before display so a secret
  cannot inject terminal escape sequences; non-UTF-8 values show as
  "binary, N bytes" and are never displayed.
- **Copy** uses the platform clipboard tool: `wl-copy --sensitive` on Wayland
  (a hint to clipboard managers), `xclip`/`xsel` on X11, `pbcopy` on macOS. If none is
  found, Copy is disabled and says what to install. OSC 52 (terminal clipboard over
  SSH) is not in v1. The status line counts down; at 30 seconds, or on quit if
  sooner, the app attempts to clear the clipboard if its hash still matches.
  Writes and cleanup run serially. The UI distinguishes cleared, changed and
  unverified outcomes. The helper cannot atomically compare and clear or remove
  history and synchronized copies. Forced termination can interrupt cleanup.
- **Compare values** groups environments by equal values ("dev, staging: same";
  "prod: different") using hashes held in memory. Never shows values or hashes.
- **Diff keys** parses each environment's value as a JSON object (top-level keys) or
  dotenv, and shows a key × environment matrix of present/missing. Parse failures say
  "not JSON or dotenv" without quoting any part of the value.

**Phase 3 — Writes.** The confirmation screen (typed secret name for `protected`
environments), then Add version (`$EDITOR` in `/dev/shm`), Promote, Roll back, Disable.

Promote creates the secret in the target environment when it is missing there (decided
2026-12-15), so the most common gap, a secret that was never created in prod, can be
fixed from the grid.

Phase 3 details (decided 2026-12-16):

- **`--readonly`** disables every write action; the title line says "read-only".
- **Review screen** before every write. It names the action, environment, project and
  secret, and says "create secret" vs "add version". Focus starts on Cancel; `esc`
  cancels. For `protected` environments Confirm stays disabled until the secret name
  is typed exactly. Confirmation is blocked if the full review cannot fit.
- **Add version** (`a`) works on cells whose secret exists. The temp file is prefilled
  with the cell's current value (empty if none), so dotenv/JSON documents can be
  edited in place. Unmodified files are ignored. For edits, one trailing newline
  is stripped and the review says so. An unchanged or empty result saves nothing.
- **Editor safety.** The temp file is in `/dev/shm`, mode 0600, removed when the
  editor exits, including on error. A run killed while its editor is open cannot
  clean up, so temp file names carry the process ID and the next start removes
  files whose process no longer exists. Without `/dev/shm` (e.g. macOS) Add version is
  unavailable. Editors can still leak contents through their own files: for
  vi/vim/nvim the tool passes flags that disable swap, undo, backup and
  viminfo/ShaDa. Other editors are not hardened; GUI editors with hot-exit backups
  (e.g. VS Code) are not safe for secrets. `$VISUAL`, then `$EDITOR`, then `vi`.
- **Promote** (`p`) picks a target environment, then reviews. The value is read and
  written inside one command and never held in the model. If the target already
  exists when creating it, refresh the column and require a new review. If creation
  succeeds but adding v1 fails, report both outcomes, keep the secret, refresh the
  destination and require a new review.
- **Roll back** (`b`) and **Disable** (`x`) act on the version selected in the
  Versions screen. Roll back needs an enabled version that is not already latest
  (disabled versions cannot be read). Disabling the last enabled version is allowed,
  with a warning. Disabling the newest version always warns that reads through
  "latest" will fail, even when earlier versions are enabled.
- After a write, the affected column reloads and the status line reports the new
  version.

## Decisions

Answers to what used to be the open questions (decided 2026-12-15).

1. **Terraform boundary: no Terraform awareness.** The tool is meant to be open source,
   and declaring containers in Terraform while setting values out of band is one team's
   practice, not a common one. v1 still manages versions only, but the grid knows nothing
   about Terraform.
2. **Blob secrets: key-level diff is in, as an explicit per-row action.** It reads the
   row's values in every environment, parses them as dotenv or JSON, and shows which key
   names each environment has. It never shows values. The grid itself still never reads
   a value.
3. **Value comparison: in, as an explicit per-row action.** Reports which environments
   hold identical values for the row. Shows equal/different only, never the values.
4. **Deploy lag: out.** No GKE access, no "is this running" indicator.
5. **Prior art: model the concepts on Doppler.** See below.
6. **Name: `gsm-tui`.**

## Doppler as the model

Doppler is a web UI, but its concepts are the reference for how this tool should feel.

| Doppler | gsm-tui |
|---|---|
| Project | One config file: a set of environments holding the same secrets |
| Environment / config (dev, stg, prd) | An environment column |
| Secrets compared across configs | The main grid |
| "Missing in other configs" indicator | Flagged row |
| Values masked until revealed | Reveal |
| Adding a secret's value to other configs | Promote |
| Review of changes before saving | Confirmation screen before every write, naming the environment and secret |
| Config log and rollback | Versions and Roll back, per secret |

Not carried over: branch and personal configs, secret references, integrations and
syncs, and Doppler's own access model (IAM stays the gate).

One real difference: a Doppler secret is a single key with a single value, while a
Secret Manager secret may hold a whole dotenv or JSON document. The key-level diff
(decision 2) is what gives blob secrets the Doppler-style per-key comparison.

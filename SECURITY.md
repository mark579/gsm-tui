# Security guide

**Until the first stable release, only current `main` receives fixes.** Release candidates are test snapshots.

## Reporting a problem

Use [GitHub's private reporting form](https://github.com/mark579/gsm-tui/security/advisories/new) to report a suspected vulnerability. Please keep sensitive details out of public issues, pull requests and discussions.

Include the commit or version, OS, expected and observed behavior, and minimal steps using synthetic demo data. Omit credentials, secret values, project and secret identifiers, config files, screenshots and raw logs.

## What each action accesses

**`gsm --readonly` blocks Secret Manager writes.** It still permits every read below, including copying to your system clipboard. For metadata-only browsing, use an identity without version access. The grid selects the newest enabled version by number. Google's `latest` can point to a disabled version.

The table lists Secret Manager permissions in addition to those needed to load the grid. Prefix each with `secretmanager.`. Scope listing to configured projects and individual operations to the relevant secrets where possible. Check [IAM permissions](https://docs.cloud.google.com/secret-manager/docs/access-control) and [Google's best practices](https://docs.cloud.google.com/secret-manager/docs/best-practices).

| Action | Data flow and lifetime | Permissions |
| --- | --- | --- |
| Load or refresh | Each project supplies names and version metadata. The grid keeps the results in memory. Filtering and navigation are local. | `secrets.list`, `versions.list` |
| Enter for history | The selected secret supplies version metadata for the history view. | `versions.list` |
| `v` open, then `v` show | The first press reads the value even while masked. Showing sends text to the terminal. Closing drops the view's value. | `versions.access` |
| `c` copy | Sends the value to a clipboard helper. Keeps a hash for cleanup. | `versions.access` |
| `=` compare | Reads each available enabled value in the row. Groups by hash and displays matching environments. | `versions.access` on each source |
| `d` diff keys | Reads the same sources and displays parsed key names. Names can themselves be sensitive. | `versions.access` on each source |
| `a` add | Reads the enabled value **before review** to prefill the editor, or starts empty. Holds edits through review. Confirming adds a version to that secret. | `versions.access` for prefill, `versions.add` for save |
| `p` promote | After confirmation, reads the source and adds a version in the destination. A missing secret is created with automatic replication and no labels. A failed add can leave it empty. | Source `versions.access`, destination `versions.add`, plus project `secrets.create` if missing |
| `b` roll back | After confirmation, copies the selected enabled version into a new version of the same secret. | `versions.access`, `versions.add` |
| `x` disable | Changes version state without reading the value. Disabling the newest version breaks reads through `latest`. | `versions.disable` |

Writes start with Cancel selected. Protected environments require the secret name. IAM enforces authorization. Canceling a review leaves earlier reads intact in any audit records. Secret Manager retains confirmed versions independently of the app.

## Local copies

- **Memory and terminal.** The app clears mutable value buffers where possible and uses the alternate screen. Go, libraries and the OS may retain copies in memory, swap or dumps. Terminal recording and scrollback can preserve displayed data.
- **Clipboard.** The app uses `wl-copy`, `xclip`, `xsel` or `pbcopy`. After 30 seconds or on normal quit it tries to read back the clipboard and clear it if the hash matches. A changed entry is left alone. The check and clear are separate. Helper failures, forced exit, clipboard history and device sync can leave copies.
- **Editor.** `$VISUAL`, `$EDITOR` or `vi` receives a file created with mode 0600 in `/dev/shm`. The app checks for the directory only. Verify its backing filesystem. Add is unavailable without it, including on typical macOS systems. The app attempts removal after editing and checks for files from dead processes at live startup. A crash or failed removal can leave files behind. Vim-family flags reduce backup and history writes. Review editor settings, plugins and network access before editing.

## Network evidence

Live mode uses the Google SDK and [Application Default Credentials](https://docs.cloud.google.com/docs/authentication/application-default-credentials) for Secret Manager. Credential discovery, token refresh, metadata services, SDK telemetry and proxy settings can affect traffic. The app has no dedicated analytics client. There is no enforced destination allowlist. [Live traffic verification remains open](https://github.com/mark579/gsm-tui/issues/6).

`gsm --demo` skips config and ADC and routes Secret Manager calls to an in-process emulator. Data resets on exit. **Your editor and clipboard are real.** Use synthetic data.

On Linux run `nix develop path:. -c make offline`. The [runner](e2e/offline.sh) builds before network isolation. The [tests](e2e/offline_test.go) trace the demo and scripted helpers, including failed IPv4 and IPv6 socket attempts. A UDP control checks detection. [CI at 5ae0a80](https://github.com/mark579/gsm-tui/actions/runs/49906164518) observed zero attempts in 11 scenarios. This evidence covers those demo workflows only.

## Check a live read in Cloud Audit Logs

1. Choose an authorized test project with a disposable synthetic secret. [Enable Data Access logging](https://docs.cloud.google.com/logging/docs/audit/configure-data-access) for Secret Manager **Data Read** before testing. These logs are [off by default](https://docs.cloud.google.com/logging/docs/audit). Ensure you can view private logs, for example via `roles/logging.privateLogViewer`.
2. Run `gsm --readonly` with just the test project configured. Note the time and version. Load the grid, then press `v` once. Expect a value read only for the latter action.
3. In Logs Explorer in the **source project**, select the test time range and filter for [Secret Manager reads](https://docs.cloud.google.com/secret-manager/docs/audit-logging).

```text
log_id("cloudaudit.googleapis.com/data_access")
protoPayload.serviceName="secretmanager.googleapis.com"
protoPayload.methodName="google.cloud.secretmanager.v1.SecretManagerService.AccessSecretVersion"
```

Check the timestamp, `protoPayload.resourceName`, status and [authentication information](https://docs.cloud.google.com/logging/docs/reference/audit/auditlog/rest/Shared.Types/AuditLog). `principalEmail` or `principalSubject` identifies the authenticated principal when available. ADC can represent a user or service account. Delegation and redaction can limit attribution. A matching record alone cannot identify the calling binary. If nothing appears, check logging settings, permissions, filters and ingestion delay before drawing conclusions.

# Standalone Go CLI

The Go candidate is named `sc-go` during development. It runs beside the
existing TypeScript `scripts/sc`; it does not replace that command. From this
directory, run `make run ARGS='--help'`, or build it with `make build`. The
default output is `bin/sc-go` (`bin/sc-go.exe` on Windows when cross-building).

## Build and install

Release builds target macOS amd64/arm64, Linux amd64/arm64, and Windows amd64.
Each binary is self-contained and does not require Node, npm, Go, `gh`, or
`tea` at runtime. Git remains required for Git-native operations. Release
artifacts are named `sc-go-<os>-<arch>` with `.exe` on Windows and include a
SHA-256 checksum file. The tagged Forgejo workflow is `.forgejo/workflows/release.yml`.

Download the artifact matching your operating system and architecture, verify
its checksum with `sha256sum -c <binary>.sha256` (on Windows use
`Get-FileHash <binary> -Algorithm SHA256` and compare the value), then place it
in a directory on `PATH`.

### Windows PATH setup

In PowerShell, create a per-user tools directory, copy `sc-go.exe` there, and
add that directory to the user PATH:

```powershell
$tools = "$env:LOCALAPPDATA\Programs\sc-go"
New-Item -ItemType Directory -Force $tools
Copy-Item .\sc-go-windows-amd64.exe "$tools\sc-go.exe"
[Environment]::SetEnvironmentVariable("Path", ([Environment]::GetEnvironmentVariable("Path", "User") + ";" + $tools), "User")
```

Open a new PowerShell or Command Prompt window and run `sc-go --help` and
`sc-go --version`. In Command Prompt, users can add the same directory through
Windows Settings → System → About → Advanced system settings → Environment
Variables → User variables → Path.

### PowerShell completion

The Cobra command supports PowerShell completion. Add this line to the current
PowerShell session to enable it:

```powershell
sc-go completion powershell | Out-String | Invoke-Expression
```

To install it persistently, append the generated script to the profile:

```powershell
sc-go completion powershell | Add-Content -Path $PROFILE
```

If the profile does not exist, create it first with
`New-Item -ItemType File -Force $PROFILE`. Restart PowerShell and verify that
`sc-go <Tab>` offers commands.

## Authentication and providers

The application owns provider authentication and never imports credentials
from `gh` or `tea`. `sc-go auth login --provider github` and
`sc-go auth login --provider forgejo --host https://forge.example` read a token
from standard input, validate it with the provider, and store it in the
operating system credential store. Do not place tokens in command-line
arguments or shell history. Use `sc-go auth status` to validate the selected
credential and `sc-go auth logout` to remove the stored credential.

The GitHub adapter uses `github.com/google/go-github` v93.0.0, and the Forgejo
adapter uses `codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4` v4.0.0; these
versions are pinned in `go/go.mod`. Each SDK handles its provider's API types
and requests inside the adapter. The adapters translate those results into
the shared provider contract, keeping the CLI and normalized output common
across GitHub and Forgejo.

Provider auto-detection recognizes `github.com` directly. For other remote
hosts, it makes a short, unauthenticated request to `/api/v1/version` and
accepts Forgejo only when the response contains a non-empty version. Unknown
hosts and failed probes stop with guidance to pass `--provider forgejo` for a
known Forgejo instance. Explicit `--provider github` or `--provider forgejo`
skips detection and supports custom deployments.

On macOS credentials use Keychain; on Windows they use Windows Credential
Manager; on Linux they use Secret Service when available. The CLI does not
fall back to plaintext files. Headless environments can supply
`SC_GITHUB_TOKEN` or `SC_FORGEJO_TOKEN` for noninteractive commands. Environment
credentials remain under the caller's control and are not removed by logout.
The command set covers repository, label, issue, pull-request, and provider
release operations; provider release creation is distinct from publishing the
`sc-go` binary artifacts described above. Git-native branch and worktree
operations remain Git commands.

`issue list`, `pr list`, and `label list` accept `--limit N` (1–100, default
30). The value caps returned results. Issue `--label` filters retain any-label
matching and are applied before the cap; internal complete label inventories
used for mutation preflight remain uncapped. `sc-go capabilities` preserves
its broad capability flags and reports scoped-label and list-limit details.
`sc-go pr merge NUMBER --method merge|squash|rebase --yes` and
`sc-go pr close NUMBER --yes` are available for both built-in providers. Both
require `SC_ALLOW_DESTRUCTIVE=1` and the per-command `--yes` flag; validation
happens before credentials or provider access. Capability output reports both
`pr_merge` and `pr_close` support.
`sc-go release create --tag TAG --title TEXT --notes-file PATH [--draft]
[--prerelease] --yes` creates a release in the selected provider repository.
It requires both `SC_ALLOW_DESTRUCTIVE=1` and `--yes`; required fields and the
notes file are validated before provider access. Capability output reports
`release_create` support. Release notes are not included in command output.
`label list --repo OWNER/NAME` accepts `--scope repo|org|all` (default `all`).
Repository labels are listed before organization labels. GitHub organization
scope is empty; Forgejo organization scope uses the repository owner's
organization labels and treats a missing organization label collection as
empty. Issue creation and label additions resolve names against all assignable
labels before writing. Label additions and removals verify the complete set of
labels attached to the issue after the change.

## Migration and rollback

The TypeScript implementation and installed `scripts/sc` entry point remain
the active command during this parallel-development phase. The Go binary is a
separate candidate named `sc-go`; it does not replace `scripts/sc` or the
command used by the source-control skill. Keep both available until cutover is
approved.

The cutover gate remains open. Work item
[#30](https://git.dageniusal.top/operator/source-control/issues/30) records
that the installed command has not switched to Go and still requires separate
cutover approval. Its compatibility pull request
[#38](https://git.dageniusal.top/operator/source-control/pulls/38) is merged.
That merge completed the compatibility work, but it did not perform the
installed-command cutover. The PR records that the Windows cross-build passed
while Windows runtime and PowerShell completion checks remain unverified
because no Windows runtime or Forgejo Actions runners are available. A
cross-build alone does not pass those gates.

Cutover requires verified compatibility, authentication, installation, and
supported-platform evidence, followed by explicit approval. If a future
approved cutover needs rollback, restore the prior TypeScript `scripts/sc`
entry point and keep the Go binary available for diagnosis. Do not delete
TypeScript sources or bundles until rollback is no longer needed.

After cutover, users must authenticate again with `sc-go auth login`: existing
`gh`/`tea` credentials are not imported. Verify credentials with `sc-go auth
status` before removing any old CLI configuration.

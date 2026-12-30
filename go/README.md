# Standalone Go CLI

`sc` is the standalone Go CLI for GitHub and Forgejo. From this directory, run
`make run ARGS='--help'`, or build it with `make build`. The default output is
`bin/sc` (`bin/sc.exe` on Windows when cross-building).

## Build and install

Release builds target macOS amd64/arm64, Linux amd64/arm64, and Windows amd64.
Each binary is self-contained and does not require Node, npm, Go, `gh`, or
`tea` at runtime. Git remains required for Git-native operations. Release
artifacts are named `sc-<os>-<arch>` with `.exe` on Windows and include a
SHA-256 checksum file. GitHub Actions publishes versioned releases only for
`v*` tags using `.github/workflows/release.yml`; the tag value is embedded as
the CLI version and release titles keep the `sc vX.Y.Z` style. The separate
Windows smoke workflow runs CI checks and does not publish artifacts or
releases.

Download the artifact matching your operating system and architecture, verify
its checksum with `sha256sum -c <binary>.sha256` (on Windows use
`Get-FileHash <binary> -Algorithm SHA256` and compare the value), then place it
in a directory on `PATH`.

### Windows PATH setup

In PowerShell, create a per-user tools directory, copy `sc.exe` there, and
add that directory to the user PATH:

```powershell
$tools = "$env:LOCALAPPDATA\Programs\sc"
New-Item -ItemType Directory -Force $tools
Copy-Item .\sc-windows-amd64.exe "$tools\sc.exe"
[Environment]::SetEnvironmentVariable("Path", ([Environment]::GetEnvironmentVariable("Path", "User") + ";" + $tools), "User")
```

Open a new PowerShell or Command Prompt window and run `sc.exe --help` and
`sc.exe --version`. In Command Prompt, users can add the same directory through
Windows Settings → System → About → Advanced system settings → Environment
Variables → User variables → Path.

### Windows MSI rehearsal

On a Windows x64 test machine, download the **rehearsal-windows-msi**
artifact from a trusted Release sc run. Extract it and use the top-level
`sc-<tag>-windows-amd64.msi` and adjacent `.sha256`. The fixture and rollback
directories contain test inputs. The MSI is unsigned. Windows may warn that
the publisher is unknown. Check the run and commit, then compare the hash
with the Actions build summary before opening the package. Stop on a mismatch
or a policy block.

In PowerShell in the extracted directory, substitute the exact tag and
SHA-256 from the build summary. Run as the intended user.

```powershell
$tag = 'v1.2.3-rc.10'
$msi = "sc-$tag-windows-amd64.msi"
$hash = (Get-FileHash -LiteralPath $msi -Algorithm SHA256).Hash.ToLowerInvariant()
if ($hash -ne '<SHA-256 from build summary>' -or
    [IO.File]::ReadAllText((Resolve-Path "$msi.sha256").Path) -cne "$hash  $msi`n") {
    throw 'Verify the package source and checksum'
}
Invoke-Item -LiteralPath $msi
```

The installer writes `%LOCALAPPDATA%\Programs\sc\sc.exe` and appends that
directory to your user PATH only if absent. If a manual copy occupies the
destination, inspect it and move it to a safe location before retrying.
If you replaced an installed copy by hand, upgrades and removal stop when
the executable differs from the recorded SHA-256. Move the replacement to
a safe folder, restore the original verified executable for the installed
tag, then retry. Keep manual copies outside the managed directory.

Install a newer verified MSI as the same user to upgrade. A failed upgrade
should restore the prior version. Check it before retrying. If recovery is
needed, remove **Source Control CLI** in **Settings → Apps → Installed apps**
and reinstall the previous verified MSI. Uninstall before downgrading.

Sign out and back in, then open a fresh terminal. In PowerShell use
`Get-Command sc -All` and `Get-Command sc.exe -All`. Windows PowerShell may
alias `sc` to `Set-Content`, and the Windows service controller
`%SystemRoot%\System32\sc.exe` typically precedes the user PATH. In Command
Prompt use `where.exe sc.exe`. Check which executable comes first before
running it. Use the full path for an unambiguous check in PowerShell:

```powershell
$cli = "$env:LOCALAPPDATA\Programs\sc\sc.exe"
& $cli --help
& $cli --version
```

Expect `sc version` followed by the full tag, including any RC suffix.
In cmd use `"%LOCALAPPDATA%\Programs\sc\sc.exe" --version`. To prioritize
the CLI for one session, prepend its folder with
`$env:Path = "$env:LOCALAPPDATA\Programs\sc;$env:Path"` in PowerShell or
`set "PATH=%LOCALAPPDATA%\Programs\sc;%PATH%"` in cmd. Use the full path
to the Windows service utility when needed.

**Removal.** Select **Uninstall** in Installed apps. Removal preserves
pre-existing PATH entries, unrelated edits, manual copies elsewhere and saved
credentials. For optional credential cleanup **before uninstalling**, run
`& $cli auth logout --provider github` as the owning user for the default
GitHub endpoint. For each additional host, use its login URL, for example
`& $cli auth logout --provider forgejo --host https://git.example.org`.
Check `$LASTEXITCODE` after each call and investigate failures before removal.
This deletes the matching `provider@host` entry under `source-control` in
Windows Credential Manager. Environment tokens and shared Git credentials
remain in place. The CLI has no separate Windows configuration directory.

### PowerShell completion

The Cobra command supports PowerShell completion. Register it for `sc.exe`
(the executable name used in PowerShell):

```powershell
$completion = sc.exe completion powershell | Out-String
$completion = $completion.Replace("-CommandName 'sc'", "-CommandName 'sc.exe'")
Invoke-Expression $completion
```

To install it persistently, append the generated script to the profile:

```powershell
$completion = sc.exe completion powershell | Out-String
$completion = $completion.Replace("-CommandName 'sc'", "-CommandName 'sc.exe'")
Add-Content -Path $PROFILE -Value $completion
```

If the profile does not exist, create it first with
`New-Item -ItemType File -Force $PROFILE`. Restart PowerShell and verify that
`sc.exe <Tab>` offers commands.

## Authentication and providers

The application owns provider authentication and never imports credentials
from `gh` or `tea`. `sc auth login --provider github` and
`sc auth login --provider forgejo --host https://forge.example` read a token
from standard input, validate it with the provider, and store it in the
operating system credential store. Do not place tokens in command-line
arguments or shell history. Use `sc auth status` to validate the selected
credential and `sc auth logout` to remove the stored credential.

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
fall back to plaintext files. Headless environments can supply `GITHUB_TOKEN`
or `GH_TOKEN` for GitHub and `FORGEJO_TOKEN` for Forgejo. Environment
credentials remain under the caller's control and are not removed by logout.
The command set covers repository, label, issue, pull-request, and provider
release operations; provider release creation is distinct from publishing the
`sc` binary artifacts described above. Git-native branch and worktree
operations remain Git commands.

`issue list`, `pr list`, and `label list` accept `--limit N` (1–100, default
30). The value caps returned results. Issue `--label` filters retain any-label
matching and are applied before the cap; internal complete label inventories
used for mutation preflight remain uncapped. `sc capabilities` preserves
its broad capability flags and reports scoped-label and list-limit details.
`sc pr merge NUMBER --method merge|squash|rebase --yes` and
`sc pr close NUMBER --yes` are available for both built-in providers. Both
require `SC_ALLOW_DESTRUCTIVE=1` and the per-command `--yes` flag; validation
happens before credentials or provider access. Capability output reports both
`pr_merge` and `pr_close` support.
`sc release create --tag TAG --title TEXT --notes-file PATH [--draft]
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

## Cutover and rollback

The Go CLI is the active implementation. `scripts/sc` is a Go-backed local
development wrapper; installed users run the standalone `sc` release binary.
The TypeScript CLI has been retired. Users authenticate again with `sc auth
login`; existing `gh`/`tea` credentials are not imported. Verify credentials
with `sc auth status`.

If a cutover regression requires rollback, revert the PR merge commit (or the
cutover commits in reverse order) to restore the previous `scripts/sc`
implementation, TypeScript sources/tests, and release workflow. The complete
PR rollback was validated in a temporary clone: reverting the PR commits in
reverse order recreated the pre-cutover `f3ceb76` tree, including the prior
TypeScript CLI and assets. Do not create a release while rollback is under
investigation.

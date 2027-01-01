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

### Windows setup EXE

On a Windows x64 machine, download the `sc-<tag>-windows-amd64-setup.exe`
asset and adjacent `.sha256` file from a trusted GitHub Release. Check the
release run and commit, then verify the installer hash before opening it.
The initial setup EXE is unsigned, so Windows may warn that its publisher is
unknown.

The installer is per-user and does not request administrator access. It
installs `sc.exe` under `%LOCALAPPDATA%\Programs\sc` and adds that directory
to the current user's PATH if it is not already present. Installing a newer
setup EXE for the same user updates the existing installation. Uninstall it
from **Settings → Apps → Installed apps**; the installer removes only its own
PATH entry and keeps other PATH entries and saved credentials.

Open a fresh terminal after install. In PowerShell use
`Get-Command sc.exe -All`; Windows PowerShell may alias `sc` to `Set-Content`,
and the Windows service controller `sc.exe` can precede the user PATH. For an
unambiguous check, run:

```powershell
$cli = "$env:LOCALAPPDATA\Programs\sc\sc.exe"
& $cli --help
& $cli --version
```

### macOS package

The PKG assets are built and lifecycle-tested in CI but are not in public
releases yet. Until activation, install the standalone macOS binary described
above. When a package is available, download the matching
`sc-<tag>-darwin-amd64.pkg` or `sc-<tag>-darwin-arm64.pkg` and adjacent
`.sha256` file from a trusted GitHub Release. Check the release run and commit,
then verify the package before opening it:

```sh
shasum -a 256 -c sc-<tag>-darwin-<arch>.pkg.sha256
```

The package installs `/usr/local/bin/sc` and the documented removal command at
`/usr/local/libexec/sc/uninstall`. It is unsigned and not notarized, so macOS
may warn before allowing the installer to open. In a fresh terminal, run
`sc --help` and `sc --version` to check the installed CLI. A newer package of
the same architecture upgrades the managed installation. Before removal, you
can optionally run `sc auth logout --provider github` as the owning user (and
repeat it for each configured Forgejo host) to remove credentials stored by
`sc`; environment tokens and shared credentials are not changed. Then remove
the package with:

```sh
sudo /usr/local/libexec/sc/uninstall
```

Removal requires the matching package receipt and ownership manifest. It
removes only the managed executable, uninstall command and receipt. It retains
credentials and configuration by default, and refuses to remove files whose
contents no longer match the package manifest.

For optional credential cleanup before uninstalling, run `& $cli auth logout
--provider github` as the owning user. For another host, include its login URL,
for example `& $cli auth logout --provider forgejo --host
https://git.example.org`.

### Linux packages

DEB and RPM package creation and native lifecycle checks run in CI, but package
assets are not enabled for public releases yet. Until activation, use the
standalone Linux binary described above. The planned package name is
`source-control-cli`; DEB and RPM packages are built for amd64 and arm64. Each
package will have an adjacent `.sha256` file.

When packages are available, download the matching
`sc-<tag>-linux-amd64.deb`, `sc-<tag>-linux-arm64.deb`,
`sc-<tag>-linux-amd64.rpm`, or `sc-<tag>-linux-arm64.rpm` file and its checksum
from a trusted GitHub Release. Verify the checksum before installation:

```sh
sha256sum -c sc-<tag>-linux-<arch>.deb.sha256
# or
sha256sum -c sc-<tag>-linux-<arch>.rpm.sha256
```

Install with the native package manager:

```sh
sudo dpkg -i ./sc-<tag>-linux-<arch>.deb
# or
sudo dnf install ./sc-<tag>-linux-<arch>.rpm
```

The package installs `/usr/bin/sc` as root with mode 0755. Open a fresh shell
and run `sc --help` and `sc --version`. Installing a newer package of the same
format and architecture uses the native package manager to upgrade it. Package
hooks refuse unmanaged destinations, including dangling links, and modified
managed files. If an upgrade is interrupted, reinstall the previous verified
package with the native package manager; keep that package until the upgrade
has been verified. Use an explicit downgrade option when the installed package
is newer:

```sh
sudo dpkg --force-downgrade -i ./previous-verified.deb
sudo rpm -Uvh --oldpackage ./previous-verified.rpm
```

Remove with the native package manager:

```sh
sudo apt remove source-control-cli
# or
sudo dnf remove source-control-cli
```

Removal deletes only package-owned files. It retains credentials and
configuration. For optional credential cleanup, use the installed CLI as the
owning user before removal, for example `sc auth logout --provider github` and
`sc auth logout --provider forgejo --host https://git.example.org`. Environment
tokens and shared credentials are not removed.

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

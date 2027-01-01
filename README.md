# source-control

`sc` is a standalone Go CLI for working with GitHub and Forgejo repositories,
issues, pull requests, labels, and releases. It makes provider API calls
directly and normalizes output across both providers.

## Install

Download the binary for your operating system and architecture from this
repository’s GitHub Releases page. Verify it with the adjacent SHA-256 file,
then place it on your `PATH`. Release assets are named
`sc-<os>-<arch>` (`.exe` on Windows). See [go/README.md](go/README.md) for
installation and authentication details.

Windows x64 releases include a per-user setup EXE and the standalone binary.
See [go/README.md](go/README.md#windows-setup-exe) for installation details.

macOS PKG creation and native lifecycle tests run in CI; the package assets are
not enabled for public releases yet. When enabled, each architecture will have
an unsigned, unnotarized PKG beside its standalone binary. See
[go/README.md](go/README.md#macos-package) for checksum, install, upgrade and
removal instructions. Until activation, use the standalone macOS binary.

Linux DEB and RPM packages are built and lifecycle-tested in CI; they are not
enabled for public releases yet. When enabled, Debian-family packages will
support amd64 and arm64, as will RPM-family packages. See
[go/README.md](go/README.md#linux-packages) for checksum, install, upgrade,
recovery and removal instructions. Until activation, use the standalone Linux
binary.

## Build from source

```sh
cd go
go test ./...
go build -o bin/sc ./cmd/sc
./bin/sc --help
```

The repository’s `scripts/sc` development entry point builds and runs the Go
CLI while preserving the caller’s working directory. Release binaries do not
require Go at runtime. Git is required for Git-native operations.

Windows runtime checks run in GitHub Actions. The Windows smoke workflow is
CI-only. Versioned releases are created only for `v*` tags by the separate
release workflow; the tag value is embedded as the CLI version, and release
titles keep the `sc vX.Y.Z` style. No `sc-go` release channel is used.

The Go provider and command contracts are documented in
[go/PROVIDER_CONTRACT.md](go/PROVIDER_CONTRACT.md) and
[references/command-contract.md](references/command-contract.md).

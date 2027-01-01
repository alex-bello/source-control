#!/usr/bin/env bash
# Build prior and failing fixtures, then exercise native package managers in Docker.
set -euo pipefail

if [[ $# -ne 6 ]]; then
  echo "usage: Test-Lifecycle.sh CURRENT_PACKAGE CURRENT_BINARY TAG ARCH deb|rpm WORK_DIR" >&2
  exit 2
fi

current=$1
binary=$2
tag=$3
arch=$4
format=$5
work=$6
root=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$root/../.." && pwd)

if [[ ${GITHUB_ACTIONS:-} != true || ${RUNNER_ENVIRONMENT:-} != github-hosted ]]; then
  echo "native package lifecycle checks require a disposable GitHub-hosted Linux runner" >&2
  exit 1
fi
if [[ ! -f "$current" || -L "$current" || ! -s "$current" ]]; then
  echo "current package must be a nonempty regular file" >&2
  exit 1
fi
current_sidecar="$current.sha256"
if [[ ! -f "$current_sidecar" || -L "$current_sidecar" ]]; then
  echo "current package must have a regular adjacent checksum" >&2
  exit 1
fi
(
  cd "$(dirname "$current")"
  sha256sum -c "$(basename "$current_sidecar")"
)
if [[ ! -f "$binary" || -L "$binary" || ! -s "$binary" ]]; then
  echo "standalone binary must be a nonempty regular file" >&2
  exit 1
fi
actual=$(uname -m)
expected=x86_64
[[ "$arch" == arm64 ]] && expected=aarch64
if [[ "$actual" != "$expected" ]]; then
  echo "expected native $expected Linux runner, got $actual" >&2
  exit 1
fi
if [[ "$format" != deb && "$format" != rpm ]]; then
  echo "unsupported Linux package format: $format" >&2
  exit 1
fi

mkdir -p "$work"
if [[ -e "$work/fixtures" || -L "$work/fixtures" ]]; then
  echo "refusing to reuse lifecycle fixture directory $work/fixtures" >&2
  exit 1
fi
mkdir -p "$work/fixtures"
work_dir=$(cd "$work" && pwd)
current_dir=$(cd "$(dirname "$current")" && pwd)
fixture="$work/fixtures/sc-linux-$arch"
failing_fixture="$work/fixtures/sc-linux-$arch-failing"
(
  cd "$repo/go"
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X git.dageniusal.top/operator/source-control/go/internal/cli.Version=v0.0.0-rc.1" \
    -o "$fixture" ./cmd/sc
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X git.dageniusal.top/operator/source-control/go/internal/cli.Version=v255.255.654" \
    -o "$failing_fixture" ./cmd/sc
)
chmod 0755 "$fixture"
chmod 0755 "$failing_fixture"

previous="$work/fixtures/sc-v0.0.0-rc.1-linux-$arch.$format"
failing="$work/fixtures/sc-v255.255.654-linux-$arch.$format"
"$root/Build.sh" "$fixture" v0.0.0-rc.1 "$arch" "$format" "$previous"
SC_PACKAGE_TEST_FAIL_POSTINSTALL=1 "$root/Build.sh" "$failing_fixture" v255.255.654 "$arch" "$format" "$failing"

platform=linux/amd64
image=debian:bookworm-slim
if [[ "$arch" == arm64 ]]; then platform=linux/arm64; fi
if [[ "$format" == rpm ]]; then image=rockylinux:9; fi

docker run --rm --platform "$platform" \
  -v "$repo:/source:ro" -v "$work_dir/fixtures:/fixtures:ro" -v "$current_dir:/current:ro" \
  "$image" /bin/sh /source/packaging/linux/Test-In-Container.sh \
    "$format" "/fixtures/$(basename "$previous")" "/current/$(basename "$current")" \
    "/fixtures/$(basename "$failing")" "$tag" "$arch"

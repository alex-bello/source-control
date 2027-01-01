#!/usr/bin/env bash
# Build one DEB or RPM from a checksum-verified standalone Linux CLI.
set -euo pipefail

if [[ $# -ne 5 ]]; then
  echo "usage: Build.sh BINARY TAG ARCH deb|rpm OUTPUT" >&2
  exit 2
fi

binary=$1
tag=$2
arch=$3
format=$4
output=$5
root=$(cd "$(dirname "$0")" && pwd)

if [[ ! -f "$binary" || -L "$binary" || ! -s "$binary" ]]; then
  echo "standalone binary must be a nonempty regular file" >&2
  exit 1
fi
if [[ "$arch" != amd64 && "$arch" != arm64 ]]; then
  echo "unsupported Linux architecture: $arch" >&2
  exit 1
fi
if [[ "$format" != deb && "$format" != rpm ]]; then
  echo "unsupported Linux package format: $format" >&2
  exit 1
fi
if [[ -e "$output" || -L "$output" || -e "$output.sha256" || -L "$output.sha256" ]]; then
  echo "refusing to replace existing package output $output" >&2
  exit 1
fi
if ! command -v nfpm >/dev/null 2>&1; then
  echo "nfpm is required; install the pinned nFPM version from the release workflow" >&2
  exit 1
fi

case "$arch" in
  amd64) expected_arch='x86-64' ;;
  arm64) expected_arch='aarch64' ;;
esac
description=$(file -b "$binary")
case "$description" in
  *"$expected_arch"*) ;;
  *) echo "expected a Linux $arch binary, got: $description" >&2; exit 1 ;;
esac

if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.([1-9][0-9]?))?$ ]]; then
  echo "unsupported release tag: $tag" >&2
  exit 1
fi
major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}
patch=${BASH_REMATCH[3]}
rc=${BASH_REMATCH[5]:-}
if (( ${#major} > 3 || ${#minor} > 3 || ${#patch} > 3 )); then
  echo "release tag exceeds supported Linux package version limits: $tag" >&2
  exit 1
fi
if (( major > 255 || minor > 255 || patch > 654 )); then
  echo "release tag exceeds supported Linux package version limits: $tag" >&2
  exit 1
fi
if [[ -n "$rc" ]] && (( rc > 98 )); then
  echo "release tag exceeds supported Linux package version limits: $tag" >&2
  exit 1
fi

base="$major.$minor.$patch"
deb_version=$base
rpm_version=$base
rpm_release=1
if [[ -n "$rc" ]]; then
  deb_version="$base~rc.$rc"
  rpm_release="0.rc.$rc"
fi
package_version=$deb_version
if [[ "$format" == rpm ]]; then package_version=$rpm_version; fi
package_release=1
if [[ "$format" == rpm ]]; then package_release=$rpm_release; fi

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/root/usr/bin" "$stage/root/usr/share/source-control-cli"
install -m 0755 "$binary" "$stage/root/usr/bin/sc"
binary_sha=$(sha256sum -- "$binary" | cut -d' ' -f1)
printf 'version=%s\narch=%s\nsha256=%s\n' "$tag" "$arch" "$binary_sha" > "$stage/root/usr/share/source-control-cli/manifest"
chmod 0644 "$stage/root/usr/share/source-control-cli/manifest"

postinstall="$root/scripts/postinstall"
if [[ ${SC_PACKAGE_TEST_FAIL_POSTINSTALL:-0} == 1 ]]; then
  postinstall="$stage/postinstall"
  cat > "$postinstall" <<'EOF'
#!/bin/sh
echo "injected Linux package postinstall failure for lifecycle recovery test" >&2
exit 78
EOF
  chmod 0755 "$postinstall"
elif [[ ${SC_PACKAGE_TEST_FAIL_POSTINSTALL:-0} != 0 ]]; then
  echo "SC_PACKAGE_TEST_FAIL_POSTINSTALL must be 0 or 1" >&2
  exit 1
fi

config="$stage/nfpm.yaml"
cat > "$config" <<EOF
name: source-control-cli
arch: $arch
platform: linux
version: $package_version
release: $package_release
maintainer: source-control maintainers
description: Standalone source-control command line interface
homepage: https://github.com/alex-bello/source-control
license: MIT
contents:
  - src: $stage/root/usr/bin/sc
    dst: /usr/bin/sc
    file_info:
      owner: root
      group: root
      mode: 0755
  - src: $stage/root/usr/share/source-control-cli/manifest
    dst: /usr/share/source-control-cli/manifest
    file_info:
      owner: root
      group: root
      mode: 0644
  - dst: /usr/share/source-control-cli
    type: dir
    file_info:
      owner: root
      group: root
      mode: 0755
scripts:
  preinstall: $root/scripts/preinstall
  postinstall: $postinstall
  preremove: $root/scripts/preremove
EOF
if [[ "$format" == rpm ]]; then
  cat >> "$config" <<EOF
rpm:
  arch: $([[ "$arch" == arm64 ]] && echo aarch64 || echo x86_64)
EOF
fi

mkdir -p "$(dirname "$output")"
nfpm package --config "$config" --packager "$format" --target "$output"
output_dir=$(dirname "$output")
output_name=$(basename "$output")
(cd "$output_dir" && sha256sum -- "$output_name" > "$output_name.sha256")

#!/bin/bash
# Build an architecture-specific flat package from a validated standalone CLI.
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: Build.sh BINARY TAG ARCH OUTPUT" >&2
  exit 2
fi

binary=$1
tag=$2
arch=$3
output=$4
identifier=top.dagenius.source-control.sc

if [[ ! -f "$binary" || -L "$binary" || ! -s "$binary" ]]; then
  echo "standalone binary must be a nonempty regular file" >&2
  exit 1
fi
if [[ "$arch" != amd64 && "$arch" != arm64 ]]; then
  echo "unsupported macOS architecture: $arch" >&2
  exit 1
fi
expected_arch=x86_64
[[ "$arch" == arm64 ]] && expected_arch=arm64
actual_archs=$(/usr/bin/lipo -archs "$binary")
[[ "$actual_archs" == "$expected_arch" ]] || {
  echo "expected a native $expected_arch standalone binary, got $actual_archs" >&2
  exit 1
}
if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.[1-9][0-9]?)?$ ]]; then
  echo "unsupported release tag: $tag" >&2
  exit 1
fi
major=${BASH_REMATCH[1]}
minor=${BASH_REMATCH[2]}
patch=${BASH_REMATCH[3]}
rc=${BASH_REMATCH[4]:-}
if (( ${#major} > 3 || ${#minor} > 3 || ${#patch} > 3 )); then
  echo "release tag exceeds supported macOS package version limits: $tag" >&2
  exit 1
fi
rc_number=0
if [[ -n "$rc" ]]; then rc_number=${rc#-rc.}; fi
if (( major > 255 || minor > 255 || patch > 654 || rc_number > 98 )); then
  echo "release tag exceeds supported macOS package version limits: $tag" >&2
  exit 1
fi
if [[ "$rc" == "-rc."* ]]; then
  package_version="$major.$minor.$patch.${rc#-rc.}"
else
  package_version="$major.$minor.$patch.99"
fi

root=$(cd "$(dirname "$0")" && pwd)
test_fail_after_binary=${SC_PACKAGE_TEST_FAIL_AFTER_BINARY:-0}
debug_log=${SC_PACKAGE_DEBUG_LOG:-}
# Serialize the path as a Bash word before inserting it into privileged hooks.
# Escape sed replacement metacharacters separately so the serialized shell text
# is preserved exactly in the generated scripts.
printf -v debug_log_assignment '%q' "$debug_log"
debug_log_sed=$(printf '%s' "$debug_log_assignment" | /usr/bin/sed -e 's/[\\&|]/\\&/g')
if [[ "$test_fail_after_binary" != 0 && "$test_fail_after_binary" != 1 ]]; then
  echo "SC_PACKAGE_TEST_FAIL_AFTER_BINARY must be 0 or 1" >&2
  exit 1
fi
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
if [[ -e "$output" || -L "$output" ]]; then
  echo "refusing to replace existing package output $output" >&2
  exit 1
fi
mkdir -p "$stage/root/usr/local/libexec/sc-package-payload"
mkdir -p "$stage/scripts"
install -m 0755 "$binary" "$stage/root/usr/local/libexec/sc-package-payload/sc"
install -m 0755 "$root/uninstall" "$stage/root/usr/local/libexec/sc-package-payload/uninstall"
sed -e "s|@SC_PACKAGE_TAG@|$tag|g" -e "s|@SC_PACKAGE_ARCH@|$arch|g" -e "s|@SC_PACKAGE_TEST_FAIL_AFTER_BINARY@|$test_fail_after_binary|g" -e "s|@SC_PACKAGE_DEBUG_LOG@|$debug_log_sed|g" "$root/scripts/postinstall" > "$stage/scripts/postinstall"
sed -e "s|@SC_PACKAGE_TAG@|$tag|g" -e "s|@SC_PACKAGE_ARCH@|$arch|g" -e "s|@SC_PACKAGE_DEBUG_LOG@|$debug_log_sed|g" "$root/scripts/preinstall" > "$stage/scripts/preinstall"
chmod 0755 "$stage/scripts/preinstall"
chmod 0755 "$stage/scripts/postinstall"
mkdir -p "$(dirname "$output")"
pkgbuild --root "$stage/root" --scripts "$stage/scripts" --identifier "$identifier" --version "$package_version" --install-location / "$output"

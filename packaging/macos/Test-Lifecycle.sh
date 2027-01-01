#!/bin/bash
# Exercise real PKG install, upgrade, conflict and removal on a disposable Mac.
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: Test-Lifecycle.sh CURRENT.pkg PREVIOUS.pkg EXPECTED_BINARY TAG" >&2
  exit 2
fi
current=$1
previous=$2
expected_binary=$3
tag=$4
binary=/usr/local/bin/sc
uninstaller=/usr/local/libexec/sc/uninstall
manifest=/var/db/source-control-cli/manifest
receipt=top.dagenius.source-control.sc

[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]] || {
  echo "lifecycle test requires a disposable GitHub-hosted macOS runner" >&2
  exit 1
}
[[ $(id -u) -ne 0 ]] || { echo "run this script as the standard runner user" >&2; exit 1; }
[[ -f "$current" && ! -L "$current" && -f "$previous" && ! -L "$previous" && -f "$expected_binary" && ! -L "$expected_binary" ]] || {
  echo "packages and expected binary must be regular files" >&2
  exit 1
}

case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  arm64) arch=arm64 ;;
  *) echo "unsupported native runner architecture: $(uname -m)" >&2; exit 1 ;;
esac
if [[ "$current" != *"darwin-$arch.pkg" ]]; then
  echo "package architecture does not match native runner $arch" >&2
  exit 1
fi

sudo -n true
for path in "$binary" "$uninstaller" "$manifest"; do
  if [[ -e "$path" || -L "$path" ]]; then
    echo "disposable runner already contains a package destination: $path" >&2
    exit 1
  fi
done
if sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null 2>&1; then
  echo "disposable runner already has the package receipt" >&2
  exit 1
fi

sentinel=/usr/local/bin/sc-unrelated-sentinel
user_sentinel="$RUNNER_TEMP/sc-user-data-sentinel"
[[ ! -e "$sentinel" && ! -L "$sentinel" ]] || { echo "sentinel path is occupied" >&2; exit 1; }
printf 'unrelated system file\n' | sudo tee "$sentinel" >/dev/null
printf 'retain this data\n' > "$user_sentinel"
trap 'sudo /bin/rm -f "$sentinel"; /bin/rm -f "$user_sentinel"' EXIT

# A foreign destination must block installation without changing it.
printf 'unmanaged sc\n' | sudo tee "$binary" >/dev/null
if sudo -n /usr/sbin/installer -pkg "$previous" -target /; then
  echo "installer unexpectedly replaced an unmanaged executable" >&2
  exit 1
fi
[[ $(sudo /bin/cat "$binary") == 'unmanaged sc' ]] || { echo "conflict changed the unmanaged file" >&2; exit 1; }
sudo /bin/rm -f "$binary"

# Install an older package, verify it, then upgrade to the requested package.
sudo -n /usr/sbin/installer -pkg "$previous" -target /
[[ -x "$binary" && -x "$uninstaller" && -f "$manifest" ]] || { echo "clean install omitted managed files" >&2; exit 1; }
sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null
old_version=$(/usr/bin/awk -F= '$1=="version" {print $2}' "$manifest")
[[ "$old_version" == v0.0.0-rc.1 ]] || { echo "unexpected previous fixture version" >&2; exit 1; }
old_cli_version=$(/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --version)
[[ "$old_cli_version" == 'sc version v0.0.0-rc.1' ]] || { echo "previous package reported '$old_cli_version'" >&2; exit 1; }
/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --help >/dev/null

sudo -n /usr/sbin/installer -pkg "$current" -target /
[[ -x "$binary" && -x "$uninstaller" && -f "$manifest" ]] || { echo "upgrade omitted managed files" >&2; exit 1; }
[[ $(/usr/bin/awk -F= '$1=="version" {print $2}' "$manifest") == "$tag" ]] || { echo "upgrade recorded the wrong version" >&2; exit 1; }
[[ $(/usr/bin/awk -F= '$1=="arch" {print $2}' "$manifest") == "$arch" ]] || { echo "upgrade recorded the wrong architecture" >&2; exit 1; }
cmp -s "$binary" "$expected_binary" || { echo "PKG payload differs from the validated standalone binary" >&2; exit 1; }
version=$(/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --version)
[[ "$version" == "sc version $tag" ]] || { echo "installed CLI reported '$version'" >&2; exit 1; }

# A modified owned file must block replacement and removal without deletion.
sudo /usr/bin/ditto "$binary" "$RUNNER_TEMP/current-sc"
printf '\nmodified\n' | sudo tee -a "$binary" >/dev/null
if sudo -n /usr/sbin/installer -pkg "$current" -target /; then
  echo "upgrade unexpectedly replaced a modified managed executable" >&2
  exit 1
fi
[[ $(sudo /usr/bin/tail -n 1 "$binary") == modified ]] || { echo "failed upgrade changed the executable" >&2; exit 1; }
sudo /usr/sbin/chown root:wheel "$RUNNER_TEMP/current-sc"
sudo /bin/chmod 0755 "$RUNNER_TEMP/current-sc"
sudo /usr/bin/ditto "$RUNNER_TEMP/current-sc" "$binary"
/bin/rm -f "$RUNNER_TEMP/current-sc"

sudo -n "$uninstaller"
[[ ! -e "$binary" && ! -L "$binary" && ! -e "$uninstaller" && ! -L "$uninstaller" && ! -e "$manifest" && ! -L "$manifest" ]] || {
  echo "uninstall left managed files behind" >&2
  exit 1
}
if sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null 2>&1; then
  echo "uninstall left the package receipt behind" >&2
  exit 1
fi
[[ -f "$sentinel" && $(/bin/cat "$sentinel") == 'unrelated system file' ]] || { echo "uninstall changed an unrelated file" >&2; exit 1; }
[[ -f "$user_sentinel" && $(/bin/cat "$user_sentinel") == 'retain this data' ]] || { echo "uninstall changed user data" >&2; exit 1; }
printf '%s native PKG lifecycle passed: clean install, conflict, upgrade, recovery guard and uninstall.\n' "$arch" >> "$GITHUB_STEP_SUMMARY"

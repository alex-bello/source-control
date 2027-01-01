#!/bin/bash
# Exercise real PKG install, upgrade, conflict and removal on a disposable Mac.
set -euo pipefail

if [[ $# -ne 5 ]]; then
  echo "usage: Test-Lifecycle.sh CURRENT.pkg PREVIOUS.pkg FAILING.pkg EXPECTED_BINARY TAG" >&2
  exit 2
fi
current=$1
previous=$2
failing=$3
expected_binary=$4
tag=$5
binary=/usr/local/bin/sc
uninstaller=/usr/local/libexec/sc/uninstall
manifest=/var/db/source-control-cli/manifest
receipt=top.dagenius.source-control.sc

[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]] || {
  echo "lifecycle test requires a disposable GitHub-hosted macOS runner" >&2
  exit 1
}
[[ $(id -u) -ne 0 ]] || { echo "run this script as the standard runner user" >&2; exit 1; }
[[ -f "$current" && ! -L "$current" && -f "$previous" && ! -L "$previous" && -f "$failing" && ! -L "$failing" && -f "$expected_binary" && ! -L "$expected_binary" ]] || {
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
hook_debug_log="$RUNNER_TEMP/sc-package-hook-debug.log"
: > "$hook_debug_log"
/bin/chmod 0644 "$hook_debug_log"
[[ ! -e "$sentinel" && ! -L "$sentinel" ]] || { echo "sentinel path is occupied" >&2; exit 1; }
[[ ! -e /private/var/tmp/source-control-cli-upgrade && ! -L /private/var/tmp/source-control-cli-upgrade ]] || { echo "upgrade recovery path is already occupied" >&2; exit 1; }
printf 'unrelated system file\n' | sudo tee "$sentinel" >/dev/null
printf 'retain this data\n' > "$user_sentinel"
trap 'sudo /bin/rm -f "$sentinel"; /bin/rm -f "$user_sentinel"' EXIT

run_injected_failure() {
  local label=$1 installer_output
  : > "$hook_debug_log"
  if installer_output=$(sudo -n /usr/sbin/installer -dumplog -pkg "$failing" -target / 2>&1); then
    echo "fault-injected $label unexpectedly succeeded" >&2
    exit 1
  fi
  printf '%s\n' "$installer_output" > "$RUNNER_TEMP/failing-$label.log"
  if ! /usr/bin/grep -Fq 'injected lifecycle failure after executable replacement' "$RUNNER_TEMP/failing-$label.log" &&
    ! /usr/bin/grep -Fq 'injected lifecycle failure after executable replacement' "$hook_debug_log"; then
    echo "failure package did not report its injected postinstall failure ($label); installer and hook logs follow:" >&2
    /bin/cat "$RUNNER_TEMP/failing-$label.log" >&2
    if [[ -s "$hook_debug_log" ]]; then
      echo "package hook diagnostics:" >&2
      /bin/cat "$hook_debug_log" >&2
    fi
    exit 1
  fi
}

# A foreign destination must block installation without changing it.
printf 'unmanaged sc\n' | sudo tee "$binary" >/dev/null
if sudo -n /usr/sbin/installer -dumplog -pkg "$previous" -target /; then
  echo "installer unexpectedly replaced an unmanaged executable" >&2
  exit 1
fi
[[ $(sudo /bin/cat "$binary") == 'unmanaged sc' ]] || { echo "conflict changed the unmanaged file" >&2; exit 1; }
sudo /bin/rm -f "$binary"

# A failed first install must roll back and leave the same package retryable.
run_injected_failure fresh-install
for path in "$binary" "$uninstaller" "$manifest" /usr/local/libexec/sc-package-payload/sc /usr/local/libexec/sc-package-payload/uninstall; do
  [[ ! -e "$path" && ! -L "$path" ]] || { echo "failed first install left $path" >&2; exit 1; }
done
if sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null 2>&1; then
  echo "failed first install left a package receipt" >&2
  exit 1
fi

# Recreate the state of an install interrupted after preinstall: an untouched
# active installation, staged payload and a clean transaction marker. The next
# install must discard only that owned state and continue successfully.
expanded_previous="$RUNNER_TEMP/previous-expanded"
/usr/sbin/pkgutil --expand-full "$previous" "$expanded_previous"
sudo /bin/mkdir -p /usr/local/libexec/sc-package-payload
sudo /usr/bin/install -m 0755 "$expanded_previous/Payload/usr/local/libexec/sc-package-payload/sc" /usr/local/libexec/sc-package-payload/sc
sudo /usr/bin/install -m 0755 "$expanded_previous/Payload/usr/local/libexec/sc-package-payload/uninstall" /usr/local/libexec/sc-package-payload/uninstall
sudo /bin/mkdir -m 0700 /private/var/tmp/source-control-cli-upgrade
printf 'clean\n' | sudo tee /private/var/tmp/source-control-cli-upgrade/state >/dev/null
sudo /usr/sbin/chown root:wheel /private/var/tmp/source-control-cli-upgrade/state
sudo /bin/chmod 0600 /private/var/tmp/source-control-cli-upgrade/state

# Install an older package, verify it, then upgrade to the requested package.
sudo -n /usr/sbin/installer -dumplog -pkg "$previous" -target /
[[ ! -e /private/var/tmp/source-control-cli-upgrade ]] || { echo "retry left the recovery backup behind" >&2; exit 1; }
[[ -x "$binary" && -x "$uninstaller" && -f "$manifest" ]] || { echo "clean install omitted managed files" >&2; exit 1; }
assert_ownership() {
  local path=$1 owner_mode=$2
  [[ $(/usr/bin/stat -f '%u:%g:%Lp' "$path") == "$owner_mode" ]] || {
    echo "unexpected owner or mode for $path: $(/usr/bin/stat -f '%u:%g:%Lp' "$path")" >&2
    exit 1
  }
}
assert_ownership "$binary" 0:0:755
assert_ownership "$uninstaller" 0:0:755
assert_ownership "$manifest" 0:0:600
sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null
old_version=$(sudo /usr/bin/awk -F= '$1=="version" {print $2}' "$manifest")
[[ "$old_version" == v0.0.0-rc.1 ]] || { echo "unexpected previous fixture version" >&2; exit 1; }
old_cli_version=$(/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --version)
[[ "$old_cli_version" == 'sc version v0.0.0-rc.1' ]] || { echo "previous package reported '$old_cli_version'" >&2; exit 1; }
/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --help >/dev/null

sudo -n /usr/sbin/installer -dumplog -pkg "$current" -target /
[[ -x "$binary" && -x "$uninstaller" && -f "$manifest" ]] || { echo "upgrade omitted managed files" >&2; exit 1; }
[[ $(sudo /usr/bin/awk -F= '$1=="version" {print $2}' "$manifest") == "$tag" ]] || { echo "upgrade recorded the wrong version" >&2; exit 1; }
[[ $(sudo /usr/bin/awk -F= '$1=="arch" {print $2}' "$manifest") == "$arch" ]] || { echo "upgrade recorded the wrong architecture" >&2; exit 1; }
assert_ownership "$binary" 0:0:755
assert_ownership "$uninstaller" 0:0:755
assert_ownership "$manifest" 0:0:600
cmp -s "$binary" "$expected_binary" || { echo "PKG payload differs from the validated standalone binary" >&2; exit 1; }
version=$(/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --version)
[[ "$version" == "sc version $tag" ]] || { echo "installed CLI reported '$version'" >&2; exit 1; }

# Force a postinstall failure after the new executable is staged into place.
# The transaction must restore every file and keep the previous receipt usable.
sudo /usr/bin/ditto "$binary" "$RUNNER_TEMP/previous-sc"
sudo /usr/bin/ditto "$uninstaller" "$RUNNER_TEMP/previous-uninstall"
sudo /usr/bin/ditto "$manifest" "$RUNNER_TEMP/previous-manifest"
run_injected_failure managed-upgrade
cmp -s "$binary" "$RUNNER_TEMP/previous-sc" || { echo "failed upgrade did not restore the executable" >&2; exit 1; }
cmp -s "$uninstaller" "$RUNNER_TEMP/previous-uninstall" || { echo "failed upgrade did not restore the uninstall command" >&2; exit 1; }
sudo /usr/bin/cmp -s "$manifest" "$RUNNER_TEMP/previous-manifest" || { echo "failed upgrade did not restore the manifest" >&2; exit 1; }
[[ ! -e /usr/local/libexec/sc-package-payload/sc && ! -e /usr/local/libexec/sc-package-payload/uninstall ]] || {
  echo "failed upgrade left staged package files behind" >&2
  exit 1
}
sudo /usr/sbin/pkgutil --pkg-info "$receipt" >/dev/null
old_after_failure=$(/usr/bin/env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" sc --version)
[[ "$old_after_failure" == "sc version $tag" ]] || { echo "failed upgrade left '$old_after_failure'" >&2; exit 1; }
assert_ownership "$binary" 0:0:755
assert_ownership "$uninstaller" 0:0:755
assert_ownership "$manifest" 0:0:600

# A modified owned file must block replacement and removal without deletion.
printf '\nmodified\n' | sudo tee -a "$binary" >/dev/null
if sudo -n /usr/sbin/installer -dumplog -pkg "$current" -target /; then
  echo "upgrade unexpectedly replaced a modified managed executable" >&2
  exit 1
fi
[[ $(sudo /usr/bin/tail -n 1 "$binary") == modified ]] || { echo "failed upgrade changed the executable" >&2; exit 1; }
sudo /usr/bin/ditto "$RUNNER_TEMP/previous-sc" "$binary"
sudo /usr/sbin/chown root:wheel "$binary"
sudo /bin/chmod 0755 "$binary"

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
printf '%s native PKG lifecycle passed: clean install, conflict, upgrade, injected rollback, ownership, permissions and uninstall.\n' "$arch" >> "$GITHUB_STEP_SUMMARY"

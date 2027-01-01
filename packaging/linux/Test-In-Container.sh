#!/bin/sh
# Native DEB/RPM lifecycle assertions; runs only in disposable CI containers.
set -eu

if [ "$#" -ne 6 ]; then
  echo "usage: Test-In-Container.sh deb|rpm PREVIOUS CURRENT FAILING TAG ARCH" >&2
  exit 2
fi
format=$1
previous=$2
current=$3
failing=$4
tag=$5
arch=$6
binary=/usr/bin/sc
manifest=/usr/share/source-control-cli/manifest

case "$arch" in
  amd64) distro_arch=amd64; rpm_arch=x86_64 ;;
  arm64) distro_arch=arm64; rpm_arch=aarch64 ;;
  *) echo "unsupported Linux architecture: $arch" >&2; exit 1 ;;
esac

install_fixture() {
  if [ "$format" = deb ]; then
    dpkg -i "$previous"
  else
    rpm -Uvh "$previous"
  fi
}

remove_package() {
  if [ "$format" = deb ]; then
    dpkg --remove source-control-cli
  else
    rpm -e source-control-cli
  fi
}

mkdir -p /root/.config/source-control-cli-test
printf 'preserve this user data\n' > /root/.config/source-control-cli-test/sentinel
mkdir -p /usr/share/source-control-cli

if [ "$format" = deb ]; then
  package=$(dpkg-deb -f "$previous" Package)
  package_arch=$(dpkg-deb -f "$previous" Architecture)
  current_version=$(dpkg-deb -f "$current" Version)
  [ "$package" = source-control-cli ] || { echo "unexpected DEB package name: $package" >&2; exit 1; }
  [ "$package_arch" = "$distro_arch" ] || { echo "unexpected DEB architecture: $package_arch" >&2; exit 1; }
else
  package_arch=$(rpm -qp --qf '%{ARCH}' "$previous")
  current_version=$(rpm -qp --qf '%{VERSION}-%{RELEASE}' "$current")
  [ "$package_arch" = "$rpm_arch" ] || { echo "unexpected RPM architecture: $package_arch" >&2; exit 1; }
fi

# The package must leave both dangling executable links and manifest paths alone.
ln -s /does-not-exist/sc "$binary"
if install_fixture; then echo "$format replaced a dangling executable symlink" >&2; exit 1; fi
[ -L "$binary" ] && [ "$(readlink "$binary")" = /does-not-exist/sc ] || { echo "$format changed a dangling executable symlink" >&2; exit 1; }
rm -f "$binary"

printf 'unmanaged sc\n' > "$binary"
if install_fixture; then echo "$format replaced an unmanaged executable" >&2; exit 1; fi
[ "$(cat "$binary")" = 'unmanaged sc' ] || { echo "$format changed the unmanaged executable" >&2; exit 1; }
rm -f "$binary"

printf 'foreign manifest\n' > "$manifest"
if install_fixture; then echo "$format replaced an unmanaged manifest" >&2; exit 1; fi
[ "$(cat "$manifest")" = 'foreign manifest' ] || { echo "$format changed an unmanaged manifest" >&2; exit 1; }
rm -f "$manifest"
ln -s /does-not-exist/manifest "$manifest"
if install_fixture; then echo "$format replaced a dangling manifest symlink" >&2; exit 1; fi
[ -L "$manifest" ] && [ "$(readlink "$manifest")" = /does-not-exist/manifest ] || { echo "$format changed a dangling manifest symlink" >&2; exit 1; }
rm -f "$manifest"
rmdir /usr/share/source-control-cli

install_fixture
[ "$(stat -c '%u:%g:%a' "$binary")" = '0:0:755' ] || { echo "unexpected $format executable ownership or mode" >&2; exit 1; }
[ "$(stat -c '%u:%g:%a' "$manifest")" = '0:0:644' ] || { echo "unexpected $format manifest ownership or mode" >&2; exit 1; }
[ "$(sc --version)" = 'sc version v0.0.0-rc.1' ] || { echo "previous $format did not execute" >&2; exit 1; }

# Missing executable plus a modified package-owned manifest must not permit removal.
cp -p "$binary" /tmp/source-control-cli-previous-sc
cp -p "$manifest" /tmp/source-control-cli-previous-manifest
rm -f "$binary"
printf 'modified manifest\n' > "$manifest"
modified_manifest_sha=$(sha256sum -- "$manifest")
modified_manifest_stat=$(stat -c '%u:%g:%a:%y' "$manifest")
if remove_package; then echo "$format removal deleted a modified manifest" >&2; exit 1; fi
[ "$(sha256sum -- "$manifest")" = "$modified_manifest_sha" ] || { echo "$format removal changed the modified manifest contents" >&2; exit 1; }
[ "$(stat -c '%u:%g:%a:%y' "$manifest")" = "$modified_manifest_stat" ] || { echo "$format removal changed the modified manifest metadata" >&2; exit 1; }
cp -p /tmp/source-control-cli-previous-sc "$binary"
cp -p /tmp/source-control-cli-previous-manifest "$manifest"
rm -f /tmp/source-control-cli-previous-sc /tmp/source-control-cli-previous-manifest

if [ "$format" = deb ]; then
  [ "$(dpkg-query -W -f='${binary:Package}' source-control-cli)" = source-control-cli ] || { echo "DEB package ownership missing" >&2; exit 1; }
  dpkg --compare-versions "$(dpkg-deb -f "$previous" Version)" lt "$current_version" || { echo "DEB package versions are not ordered" >&2; exit 1; }
  dpkg -i "$current"
else
  [ "$(rpm -qf --qf '%{NAME}' "$binary")" = source-control-cli ] || { echo "RPM package ownership missing" >&2; exit 1; }
  rpm --eval "%{lua:assert(rpm.vercmp(\"$(rpm -qp --qf '%{VERSION}-%{RELEASE}' "$previous")\",\"$current_version\") < 0)}" >/dev/null || { echo "RPM package versions are not ordered" >&2; exit 1; }
  rpm -Uvh "$current"
fi
[ "$(sc --version)" = "sc version $tag" ] || { echo "current $format did not execute" >&2; exit 1; }

if [ "$format" = deb ]; then
  if dpkg -i "$failing"; then echo "fault-injected DEB upgrade unexpectedly succeeded" >&2; exit 1; fi
  if [ "$(sc --version 2>/dev/null || true)" != 'sc version v0.0.0-rc.1' ]; then
    dpkg --force-downgrade -i "$previous"
  fi
else
  if rpm_output=$(rpm -Uvh "$failing" 2>&1); then rpm_status=0; else rpm_status=$?; fi
  printf '%s\n' "$rpm_output"
  printf 'fault-injected RPM transaction exit status: %s\n' "$rpm_status"
  printf '%s\n' "$rpm_output" | grep -Fq 'injected Linux package postinstall failure' || {
    echo "RPM output did not contain the injected postinstall failure" >&2
    exit 1
  }
  [ "$(sc --version 2>/dev/null || true)" = 'sc version v255.255.654' ] || {
    echo "fault-injected RPM package was not installed after the failed postinstall" >&2
    exit 1
  }
  rpm -Uvh --oldpackage "$previous"
fi
[ "$(sc --version)" = 'sc version v0.0.0-rc.1' ] || { echo "previous verified $format did not recover the failed upgrade" >&2; exit 1; }

remove_package
[ ! -e "$binary" ] || { echo "$format removal left its executable" >&2; exit 1; }
[ ! -e "$manifest" ] || { echo "$format removal left its manifest" >&2; exit 1; }
[ "$(cat /root/.config/source-control-cli-test/sentinel)" = 'preserve this user data' ] || { echo "$format removal changed user data" >&2; exit 1; }
printf '%s %s native lifecycle passed: dangling links, unmanaged files, ownership, upgrade recovery and removal.\n' "$format" "$arch"

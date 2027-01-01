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

case "$arch" in
  amd64) distro_arch=amd64; rpm_arch=x86_64 ;;
  arm64) distro_arch=arm64; rpm_arch=aarch64 ;;
  *) echo "unsupported Linux architecture: $arch" >&2; exit 1 ;;
esac
mkdir -p /root/.config/source-control-cli-test
printf 'preserve this user data\n' > /root/.config/source-control-cli-test/sentinel

if [ "$format" = deb ]; then
  package=$(dpkg-deb -f "$previous" Package)
  package_arch=$(dpkg-deb -f "$previous" Architecture)
  current_tag=$(dpkg-deb -f "$current" Version)
  [ "$package" = source-control-cli ] || { echo "unexpected DEB package name: $package" >&2; exit 1; }
  [ "$package_arch" = "$distro_arch" ] || { echo "unexpected DEB architecture: $package_arch" >&2; exit 1; }
  printf 'unmanaged sc\n' > "$binary"
  if dpkg -i "$previous"; then echo "DEB replaced an unmanaged executable" >&2; exit 1; fi
  [ "$(cat "$binary")" = 'unmanaged sc' ] || { echo "DEB conflict changed the unmanaged file" >&2; exit 1; }
  rm -f "$binary"
  if [ "$(sc --version 2>/dev/null || true)" != 'sc version v0.0.0-rc.1' ]; then
    dpkg -i "$previous"
  fi
  [ "$(dpkg-query -W -f='${binary:Package}' source-control-cli)" = source-control-cli ] || { echo "DEB package ownership missing" >&2; exit 1; }
  [ "$(stat -c '%u:%g:%a' "$binary")" = '0:0:755' ] || { echo "unexpected DEB file ownership or mode" >&2; exit 1; }
  [ "$(stat -c '%u:%g:%a' /usr/share/source-control-cli/manifest)" = '0:0:644' ] || { echo "unexpected DEB manifest ownership or mode" >&2; exit 1; }
  [ "$(sc --version)" = 'sc version v0.0.0-rc.1' ] || { echo "previous DEB did not execute" >&2; exit 1; }
  dpkg --compare-versions "$(dpkg-deb -f "$previous" Version)" lt "$current_tag" || { echo "DEB package versions are not ordered" >&2; exit 1; }
  dpkg -i "$current"
  [ "$(sc --version)" = "sc version $tag" ] || { echo "current DEB did not execute" >&2; exit 1; }
  if dpkg -i "$failing"; then echo "fault-injected DEB upgrade unexpectedly succeeded" >&2; exit 1; fi
  if [ "$(sc --version)" != 'sc version v0.0.0-rc.1' ]; then
    dpkg --force-downgrade -i "$previous"
  fi
  if [ "$(sc --version)" != 'sc version v0.0.0-rc.1' ]; then
    echo "previous verified DEB did not recover the failed upgrade" >&2
    exit 1
  fi
else
  package_arch=$(rpm -qp --qf '%{ARCH}' "$previous")
  current_version=$(rpm -qp --qf '%{VERSION}-%{RELEASE}' "$current")
  [ "$package_arch" = "$rpm_arch" ] || { echo "unexpected RPM architecture: $package_arch" >&2; exit 1; }
  printf 'unmanaged sc\n' > "$binary"
  if rpm -Uvh "$previous"; then echo "RPM replaced an unmanaged executable" >&2; exit 1; fi
  [ "$(cat "$binary")" = 'unmanaged sc' ] || { echo "RPM conflict changed the unmanaged file" >&2; exit 1; }
  rm -f "$binary"
  rpm -Uvh --oldpackage "$previous"
  [ "$(rpm -qf --qf '%{NAME}' "$binary")" = source-control-cli ] || { echo "RPM package ownership missing" >&2; exit 1; }
  [ "$(stat -c '%u:%g:%a' "$binary")" = '0:0:755' ] || { echo "unexpected RPM file ownership or mode" >&2; exit 1; }
  [ "$(stat -c '%u:%g:%a' /usr/share/source-control-cli/manifest)" = '0:0:644' ] || { echo "unexpected RPM manifest ownership or mode" >&2; exit 1; }
  [ "$(sc --version)" = 'sc version v0.0.0-rc.1' ] || { echo "previous RPM did not execute" >&2; exit 1; }
  rpm --eval "%{lua:assert(rpm.vercmp(\"$(rpm -qp --qf '%{VERSION}-%{RELEASE}' "$previous")\",\"$current_version\") < 0)}" >/dev/null || { echo "RPM package versions are not ordered" >&2; exit 1; }
  rpm -Uvh "$current"
  [ "$(sc --version)" = "sc version $tag" ] || { echo "current RPM did not execute" >&2; exit 1; }
  if rpm -Uvh "$failing"; then echo "fault-injected RPM upgrade unexpectedly succeeded" >&2; exit 1; fi
  if [ "$(sc --version 2>/dev/null || true)" != 'sc version v0.0.0-rc.1' ]; then
    rpm -Uvh --oldpackage "$previous"
  fi
  if [ "$(sc --version)" != 'sc version v0.0.0-rc.1' ]; then
    echo "previous verified RPM did not recover the failed upgrade" >&2
    exit 1
  fi
fi

if [ "$format" = deb ]; then
  dpkg --remove source-control-cli
else
  rpm -e source-control-cli
fi
[ ! -e "$binary" ] || { echo "package removal left its executable" >&2; exit 1; }
[ ! -e /usr/share/source-control-cli/manifest ] || { echo "package removal left its manifest" >&2; exit 1; }
[ "$(cat /root/.config/source-control-cli-test/sentinel)" = 'preserve this user data' ] || { echo "package removal changed user data" >&2; exit 1; }
printf '%s %s native lifecycle passed: conflict, install, upgrade, failed-upgrade recovery and removal.\n' "$format" "$arch"

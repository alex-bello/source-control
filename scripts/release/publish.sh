#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${COMMIT:?COMMIT is required}"
: "${GH_REPO:?GH_REPO is required}"
: "${GH_TOKEN:?GH_TOKEN is required}"

GH_BIN=${GH_BIN:-gh}
ASSET_DIR=${ASSET_DIR:-release-assets}
PACKAGE_ARTIFACT_DIR=${PACKAGE_ARTIFACT_DIR:-package-artifacts}
RUNNER_TEMP=${RUNNER_TEMP:-${TMPDIR:-/tmp}}
PLAN_FILE="$RUNNER_TEMP/sc-release-plan.json"
DOWNLOAD_DIR="$RUNNER_TEMP/sc-release-verify"
API="repos/$GH_REPO"
MARKER="<!-- source-control-release-run: $GH_REPO $VERSION $COMMIT -->"

cd "$(dirname "$0")/../../go"
go run ./cmd/release plan > "$PLAN_FILE"
cd - >/dev/null

mapfile -t binaries < <(jq -r '.binaries[].name' "$PLAN_FILE")
mapfile -t packages < <(jq -r '.packages[].name' "$PLAN_FILE")
if [[ ${#binaries[@]} -ne 5 || ${#packages[@]} -ne 7 ]]; then
  echo "release plan must contain five binaries and seven installers" >&2
  exit 1
fi
assets=("${binaries[@]}" "${packages[@]}")
mkdir -p "$ASSET_DIR"

# Preserve artifact boundaries until every platform job is accounted for.
# Flattening first could hide duplicate basenames from two artifacts.
package_artifacts=()
for name in "${packages[@]}"; do
  case "$name" in
    *-darwin-amd64.pkg) artifact=macos-package-amd64 ;;
    *-darwin-arm64.pkg) artifact=macos-package-arm64 ;;
    *-linux-amd64.deb) artifact=linux-package-deb-amd64 ;;
    *-linux-amd64.rpm) artifact=linux-package-rpm-amd64 ;;
    *-linux-arm64.deb) artifact=linux-package-deb-arm64 ;;
    *-linux-arm64.rpm) artifact=linux-package-rpm-arm64 ;;
    *-windows-amd64-setup.exe) artifact=rehearsal-windows-setup ;;
    *) echo "unrecognized installer in plan: $name" >&2; exit 1 ;;
  esac
  if [[ "$artifact" == rehearsal-windows-setup ]]; then
    continue
  fi
  package_artifacts+=("$artifact")
  path="$PACKAGE_ARTIFACT_DIR/$artifact/$name"
  checksum="$path.sha256"
  dir="$PACKAGE_ARTIFACT_DIR/$artifact"
  if [[ ! -d "$dir" || -L "$dir" || ! -f "$path" || -L "$path" || ! -s "$path" || ! -f "$checksum" || -L "$checksum" || ! -s "$checksum" ]]; then
    echo "missing, empty, or unsafe package artifact or checksum: $artifact/$name" >&2
    exit 1
  fi
  # Plan names are constrained, and ls preserves directory entries without following links.
  # shellcheck disable=SC2012
  mapfile -t files < <(ls -1A "$dir" | LC_ALL=C sort)
  if [[ ${#files[@]} -ne 2 || "${files[0]}" != "$name" || "${files[1]}" != "$name.sha256" ]]; then
    echo "unexpected or duplicate package files in artifact: $artifact" >&2
    exit 1
  fi
  expected_line=$(cd "$dir" && sha256sum -- "$name")
  if ! cmp -s "$checksum" <(printf '%s\n' "$expected_line"); then
    echo "package checksum does not exactly match its payload: $artifact/$name" >&2
    exit 1
  fi
  cp -- "$path" "$ASSET_DIR/$name"
  cp -- "$checksum" "$ASSET_DIR/$name.sha256"
done
mapfile -t expected_package_artifacts < <(printf '%s\n' "${package_artifacts[@]}" | LC_ALL=C sort -u)
# shellcheck disable=SC2012
mapfile -t actual_package_artifacts < <(ls -1A "$PACKAGE_ARTIFACT_DIR" | LC_ALL=C sort)
if [[ "${actual_package_artifacts[*]}" != "${expected_package_artifacts[*]}" ]]; then
  echo "installer artifact allowlist mismatch" >&2
  diff -u <(printf '%s\n' "${expected_package_artifacts[@]}") <(printf '%s\n' "${actual_package_artifacts[@]}") >&2 || true
  exit 1
fi
expected=()
for name in "${assets[@]}"; do
  expected+=("$name" "$name.sha256")
done
mapfile -t expected < <(printf '%s\n' "${expected[@]}" | LC_ALL=C sort)

for name in "${assets[@]}"; do
  path="$ASSET_DIR/$name"
  if [[ ! -f "$path" || -L "$path" || ! -s "$path" ]]; then
    echo "missing, empty, or unsafe release asset: $name" >&2
    exit 1
  fi
  if [[ ! -f "$path.sha256" || -L "$path.sha256" || ! -s "$path.sha256" ]]; then
    echo "missing, empty, or unsafe checksum: $name.sha256" >&2
    exit 1
  fi
  expected_line=$(cd "$ASSET_DIR" && sha256sum -- "$name")
  if ! cmp -s "$path.sha256" <(printf '%s\n' "$expected_line"); then
    echo "checksum does not exactly match its payload: $name" >&2
    exit 1
  fi
done
# shellcheck disable=SC2012
mapfile -t actual < <(ls -1A "$ASSET_DIR" | LC_ALL=C sort)
if [[ "${actual[*]}" != "${expected[*]}" ]]; then
  echo "release asset allowlist mismatch" >&2
  diff -u <(printf '%s\n' "${expected[@]}") <(printf '%s\n' "${actual[@]}") >&2 || true
  exit 1
fi

verify_tag_commit() {
  local revision sha
  revision=$("$GH_BIN" api "$API/git/ref/tags/$VERSION" --jq '.object')
  while [[ $(jq -r '.type' <<< "$revision") == tag ]]; do
    sha=$(jq -r '.sha' <<< "$revision")
    revision=$("$GH_BIN" api "$API/git/tags/$sha" --jq '.object')
  done
  jq -e --arg commit "$COMMIT" '.type == "commit" and .sha == $commit' <<< "$revision" >/dev/null
}

# Bind the initial stage to the tested commit.
verify_tag_commit

get_release() {
  local err="$RUNNER_TEMP/sc-release-view.err"
  if "$GH_BIN" api "$API/releases/tags/$VERSION" > "$RUNNER_TEMP/sc-release-view.json" 2>"$err"; then
    return 0
  fi
  if grep -qE 'HTTP 404|Not Found' "$err"; then
    rm -f "$RUNNER_TEMP/sc-release-view.json"
    return 1
  fi
  cat "$err" >&2
  return 2
}

if get_release; then
  :
else
  result=$?
  if [[ $result -ne 1 ]]; then exit "$result"; fi
fi

if [[ ! -f "$RUNNER_TEMP/sc-release-view.json" ]]; then
  notes=$("$GH_BIN" api "$API/releases/generate-notes" -f "tag_name=$VERSION" -f "target_commitish=$COMMIT" --jq '.body')
  body=$(printf 'WARNING: Windows and macOS packages are unsigned. The macOS package is not notarized.\n\n%s\n\n%s' "$notes" "$MARKER")
  "$GH_BIN" release create "$VERSION" --repo "$GH_REPO" --draft --verify-tag --title "sc $VERSION" --notes "$body"
  get_release
fi

release_id=$(jq -er '.id' "$RUNNER_TEMP/sc-release-view.json")
is_draft=$(jq -r '.draft' "$RUNNER_TEMP/sc-release-view.json")
body=$(jq -r '.body // ""' "$RUNNER_TEMP/sc-release-view.json")
jq -e --arg tag "$VERSION" --arg title "sc $VERSION" '.tag_name == $tag and .name == $title' "$RUNNER_TEMP/sc-release-view.json" >/dev/null
has_marker=false
if [[ "$body" == *"$MARKER"* ]]; then has_marker=true; fi
if [[ "$has_marker" != true && "$is_draft" == true ]]; then
  echo "refusing to alter a foreign release for $VERSION" >&2
  exit 1
fi

verify_assets() {
  local release_id=$1 name remote_names asset_json url target
  asset_json=$("$GH_BIN" api --paginate "$API/releases/$release_id/assets?per_page=100" | jq -s 'add')
  mapfile -t remote_names < <(jq -r '.[].name' <<< "$asset_json" | LC_ALL=C sort)
  for name in "${remote_names[@]}"; do
    if ! printf '%s\n' "${expected[@]}" | grep -Fxq -- "$name"; then
      echo "release contains unexpected asset: $name" >&2
      return 1
    fi
  done
  rm -rf "$DOWNLOAD_DIR"
  mkdir -p "$DOWNLOAD_DIR"
  while IFS= read -r name; do
    [[ -n "$name" ]] || continue
    url=$(jq -er --arg name "$name" '.[] | select(.name == $name) | .url' <<< "$asset_json")
    target="$DOWNLOAD_DIR/$name"
    "$GH_BIN" api "$url" -H 'Accept: application/octet-stream' > "$target"
    if [[ ! -s "$target" ]] || ! cmp -s "$ASSET_DIR/$name" "$target"; then
      echo "release asset differs from the tested bytes: $name" >&2
      return 1
    fi
  done < <(printf '%s\n' "${remote_names[@]}")
}

verify_assets "$release_id"
asset_json=$("$GH_BIN" api --paginate "$API/releases/$release_id/assets?per_page=100" | jq -s 'add')
mapfile -t present < <(jq -r '.[].name' <<< "$asset_json")
missing=()
for name in "${expected[@]}"; do
  if ! printf '%s\n' "${present[@]}" | grep -Fxq -- "$name"; then
    missing+=("$ASSET_DIR/$name")
  fi
done
if [[ ${#missing[@]} -gt 0 ]]; then
  if [[ "$is_draft" != true ]]; then
    echo "public release is missing expected assets; refusing to modify it" >&2
    exit 1
  fi
  "$GH_BIN" release upload "$VERSION" --repo "$GH_REPO" "${missing[@]}"
fi

verify_assets "$release_id"
asset_json=$("$GH_BIN" api --paginate "$API/releases/$release_id/assets?per_page=100" | jq -s 'add')
mapfile -t present < <(jq -r '.[].name' <<< "$asset_json" | LC_ALL=C sort)
if [[ "$has_marker" != true ]]; then
  if [[ "${present[*]}" != "${expected[*]}" ]]; then
    echo "unmarked public release is not identical to the tested asset set" >&2
    exit 1
  fi
  echo "Verified identical public release $VERSION with 24 assets: $(jq -r '.html_url' "$RUNNER_TEMP/sc-release-view.json")" >> "${GITHUB_STEP_SUMMARY:-/dev/null}"
  exit 0
fi
if [[ "${present[*]}" != "${expected[*]}" ]]; then
  echo "release does not contain the exact 24-asset allowlist" >&2
  exit 1
fi

if [[ "$is_draft" == true ]]; then
  # Recheck immediately before the irreversible draft-to-public transition.
  verify_tag_commit
  "$GH_BIN" api "$API/releases/$release_id" -X PATCH -F draft=false >/dev/null
fi
get_release
jq -e --arg marker "$MARKER" '.draft == false and (.body | contains($marker))' "$RUNNER_TEMP/sc-release-view.json" >/dev/null
verify_assets "$release_id"
asset_json=$("$GH_BIN" api --paginate "$API/releases/$release_id/assets?per_page=100" | jq -s 'add')
mapfile -t present < <(jq -r '.[].name' <<< "$asset_json" | LC_ALL=C sort)
if [[ "${present[*]}" != "${expected[*]}" ]]; then
  echo "public release asset allowlist changed during promotion" >&2
  exit 1
fi
echo "Verified public release $VERSION with 24 assets: $(jq -r '.html_url' "$RUNNER_TEMP/sc-release-view.json")" >> "${GITHUB_STEP_SUMMARY:-/dev/null}"

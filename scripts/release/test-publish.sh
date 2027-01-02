#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/assets" "$tmp/downloads"
export VERSION=v0.0.0-rc.10
export COMMIT=0123456789abcdef0123456789abcdef01234567
export GH_REPO=example/source-control
export GH_TOKEN=test-token
export GH_BIN="$tmp/bin/gh"
export GH_TEST_STATE="$tmp/state.json"
export GH_TEST_ASSETS="$tmp/downloads"
export ASSET_DIR="$tmp/assets"
export PACKAGE_ARTIFACT_DIR="$tmp/package-artifacts"
export RUNNER_TEMP="$tmp"
export GITHUB_STEP_SUMMARY="$tmp/summary.md"

cat > "$GH_BIN" <<'PY'
#!/usr/bin/env python3
import json, os, pathlib, shutil, sys

state_path = pathlib.Path(os.environ['GH_TEST_STATE'])
remote_dir = pathlib.Path(os.environ['GH_TEST_ASSETS'])
state = json.loads(state_path.read_text()) if state_path.exists() else {'release': None, 'fail_once': False}
state.setdefault('tag_queries', 0)
args = sys.argv[1:]

def save():
    state_path.write_text(json.dumps(state))

if args[0] == 'api':
    if '--paginate' in args:
        endpoint = args[-1].split('?', 1)[0]
    else:
        endpoint = next((x for x in args[1:] if x.startswith('repos/') or x.startswith('asset://')), '')
    if endpoint.endswith('/git/ref/tags/' + os.environ['VERSION']):
        state['tag_queries'] += 1
        save()
        commit = os.environ['COMMIT']
        if state.get('move_tag_on_second_lookup') and state['tag_queries'] > 1:
            commit = 'ffffffffffffffffffffffffffffffffffffffff'
        print(json.dumps({'type': 'commit', 'sha': commit}))
    elif endpoint.endswith('/releases/generate-notes'):
        print(json.dumps({'body': 'Generated notes'}))
    elif endpoint.endswith('/releases/tags/' + os.environ['VERSION']):
        release = state.get('release')
        if not release:
            print('HTTP 404: Not Found', file=sys.stderr)
            sys.exit(1)
        print(json.dumps(release))
    elif '/assets' in endpoint:
        print(json.dumps(state['release']['assets']))
    elif endpoint.startswith('asset://'):
        sys.stdout.buffer.write((remote_dir / endpoint.removeprefix('asset://')).read_bytes())
    elif '-X' in args and 'PATCH' in args:
        state['release']['draft'] = False
        save()
        print('{}')
    else:
        print('unsupported fake api request: ' + ' '.join(args), file=sys.stderr)
        sys.exit(2)
elif args[0] == 'release' and args[1] == 'create':
    notes = args[args.index('--notes') + 1]
    title = args[args.index('--title') + 1]
    release = {'id': 7, 'tag_name': os.environ['VERSION'], 'name': title, 'draft': True, 'body': notes, 'html_url': 'https://example.test/release', 'assets': []}
    state['release'] = release
    save()
    print(release['html_url'])
elif args[0] == 'release' and args[1] == 'upload':
    release = state['release']
    for path in args[5:]:
        source = pathlib.Path(path)
        if source.name in {x['name'] for x in release['assets']}:
            continue
        remote_dir.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, remote_dir / source.name)
        release['assets'].append({'name': source.name, 'url': 'asset://' + source.name})
        save()
        if state.get('fail_once'):
            state['fail_once'] = False
            save()
            print('simulated interrupted upload', file=sys.stderr)
            sys.exit(1)
else:
    print('unsupported fake gh command: ' + ' '.join(args), file=sys.stderr)
    sys.exit(2)
PY
chmod +x "$GH_BIN"

cd "$root/go"
go run ./cmd/release plan > "$tmp/plan.json"
while IFS= read -r name; do
  printf 'tested:%s\n' "$name" > "$ASSET_DIR/$name"
  (cd "$ASSET_DIR" && sha256sum "$name" > "$name.sha256")
done < <(jq -r '.binaries[].name' "$tmp/plan.json")
while IFS= read -r name; do
  case "$name" in
    *-darwin-amd64.pkg) artifact=macos-package-amd64 ;;
    *-darwin-arm64.pkg) artifact=macos-package-arm64 ;;
    *-linux-amd64.deb) artifact=linux-package-deb-amd64 ;;
    *-linux-amd64.rpm) artifact=linux-package-rpm-amd64 ;;
    *-linux-arm64.deb) artifact=linux-package-deb-arm64 ;;
    *-linux-arm64.rpm) artifact=linux-package-rpm-arm64 ;;
    *) echo "unexpected test plan package: $name" >&2; exit 1 ;;
  esac
  mkdir -p "$PACKAGE_ARTIFACT_DIR/$artifact"
  printf 'tested:%s\n' "$name" > "$PACKAGE_ARTIFACT_DIR/$artifact/$name"
  (cd "$PACKAGE_ARTIFACT_DIR/$artifact" && sha256sum "$name" > "$name.sha256")
done < <(jq -r '.packages[] | select(.goos != "windows") | .name' "$tmp/plan.json")
while IFS= read -r name; do
  printf 'tested:%s\n' "$name" > "$ASSET_DIR/$name"
done < <(jq -r '.packages[] | select(.goos == "windows") | .name' "$tmp/plan.json")
windows_name=$(jq -r '.packages[] | select(.goos == "windows") | .name' "$tmp/plan.json")
(cd "$ASSET_DIR" && sha256sum "$windows_name" > "$windows_name.sha256")
cd "$root"

publish_needs=$(awk '/^  publish:/{inside=1; next} inside && /^    needs:/{print; exit}' .github/workflows/release.yml)
for gate in macos-lifecycle linux-lifecycle windows-lifecycle; do
  if [[ "$publish_needs" != *"$gate"* ]]; then
    echo "release publication is not gated on $gate" >&2
    exit 1
  fi
done
windows_lifecycle=$(awk '/^  windows-lifecycle:/{inside=1} inside && /^  publish:/{exit} inside{print}' .github/workflows/release.yml)
publisher=$(awk '/^  publish:/{inside=1} inside{print}' .github/workflows/release.yml)
if [[ "$windows_lifecycle" != *'needs.windows-installer.outputs.fixture_artifact'* || "$windows_lifecycle" != *'path: setup/fixture'* ]]; then
  echo "Windows lifecycle is missing its older setup fixture artifact" >&2
  exit 1
fi
if [[ "$publisher" != *'needs.windows-installer.outputs.artifact'* || "$publisher" == *'fixture_artifact'* || "$publisher" == *'fixture/'* ]]; then
  echo "publisher must receive only the current Windows setup artifact" >&2
  exit 1
fi

run_publisher() { bash scripts/release/publish.sh; }

# An interrupted upload leaves a matching draft and retry publishes exactly the same run.
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
open(sys.argv[1],'w').write(json.dumps({'release':None,'fail_once':True}))
PY
if run_publisher; then
  echo 'expected interrupted upload to fail' >&2
  exit 1
fi
run_publisher
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
r=json.load(open(sys.argv[1]))['release']
assert r['draft'] is False
assert len(r['assets']) == 24
assert r['name'] == 'sc v0.0.0-rc.10'
assert 'Generated notes' in r['body']
assert 'WARNING: Windows and macOS packages are unsigned.' in r['body']
assert 'source-control-release-run: example/source-control v0.0.0-rc.10 0123456789abcdef0123456789abcdef01234567' in r['body']
PY

# A tag movement after uploads blocks the draft-to-public transition.
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
open(sys.argv[1],'w').write(json.dumps({'release':None,'fail_once':False,'move_tag_on_second_lookup':True}))
PY
if run_publisher; then
  echo 'expected moved tag to block promotion' >&2
  exit 1
fi
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
r=json.load(open(sys.argv[1]))['release']
assert r['draft'] is True
assert len(r['assets']) == 24
assert json.load(open(sys.argv[1]))['tag_queries'] == 2
PY

# Identical public releases succeed even when they predate the run marker.
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
p=sys.argv[1]; s=json.load(open(p)); s['release']['draft']=False; s['release']['body']='Generated notes'; s['move_tag_on_second_lookup']=False; s['tag_queries']=0; open(p,'w').write(json.dumps(s))
PY
run_publisher

# A draft without the exact run marker is foreign and remains untouched.
python3 - "$GH_TEST_STATE" <<'PY'
import json,sys
p=sys.argv[1]; s=json.load(open(p)); s['release']['draft']=True; open(p,'w').write(json.dumps(s))
PY
if run_publisher; then
  echo 'expected foreign draft to block' >&2
  exit 1
fi

# A conflicting pre-existing byte sequence blocks publication.
python3 - "$GH_TEST_STATE" "$GH_TEST_ASSETS" <<'PY'
import json,pathlib,sys
p=pathlib.Path(sys.argv[1]); s=json.load(p.open()); s['release']['draft']=False
marker='<!-- source-control-release-run: example/source-control v0.0.0-rc.10 0123456789abcdef0123456789abcdef01234567 -->'
s['release']['body'] += '\n' + marker
pathlib.Path(sys.argv[2],s['release']['assets'][0]['name']).write_text('tampered')
p.write_text(json.dumps(s))
PY
if run_publisher; then
  echo 'expected corrupt existing asset to block' >&2
  exit 1
fi

# Missing, mismatched, and extra staged assets fail before any provider mutation.
rm -f "$ASSET_DIR/sc-darwin-amd64"
if run_publisher; then echo 'expected missing asset to block' >&2; exit 1; fi
printf 'restored\n' > "$ASSET_DIR/sc-darwin-amd64"
(cd "$ASSET_DIR" && sha256sum sc-darwin-amd64 > sc-darwin-amd64.sha256)
sidecar=$(find "$PACKAGE_ARTIFACT_DIR/macos-package-amd64" -type f -name '*.sha256' -print -quit)
printf 'corrupt\n' >> "$sidecar"
if run_publisher; then echo 'expected corrupt package sidecar to block' >&2; exit 1; fi
package_file=${sidecar%.sha256}
(cd "$(dirname "$sidecar")" && sha256sum "$(basename "$package_file")" > "$(basename "$sidecar")")
printf 'duplicate\n' > "$PACKAGE_ARTIFACT_DIR/macos-package-amd64/duplicate"
if run_publisher; then echo 'expected duplicate package artifact to block' >&2; exit 1; fi
rm "$PACKAGE_ARTIFACT_DIR/macos-package-amd64/duplicate"
printf 'extra\n' > "$ASSET_DIR/unexpected"
if run_publisher; then echo 'expected unexpected asset to block' >&2; exit 1; fi
echo 'publish test double passed: retry, exact asset set, conflict, and invalid staging'

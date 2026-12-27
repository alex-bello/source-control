# Common workflows

Build and run the standalone Go CLI:

```sh
(cd go && go test ./... && go build -o bin/sc ./cmd/sc)
./go/bin/sc --help
./go/bin/sc issue view 42 --provider forgejo --repo owner/project
```

In a source checkout, `scripts/sc` builds and runs the Go CLI as a development
wrapper. Installed users run `sc` from `PATH`:

```sh
scripts/sc issue view 42 --provider forgejo --repo owner/project
sc issue view 42 --provider forgejo --repo owner/project
```

Inspect an issue without fetching unnecessary comments:

```sh
sc issue view 42 --provider forgejo --repo owner/project
```

Read comments only when needed:

```sh
sc issue comments 42 --provider forgejo --repo owner/project
```

List labeled work consistently on either provider:

```sh
sc issue list --provider forgejo --repo owner/project --limit 50 --state open --label "help wanted"
```

Create and publish a local branch with Git:

```sh
git switch -c codex/feature
git push -u origin codex/feature
```

Create an issue from prepared text:

```sh
sc issue create \
  --provider forgejo \
  --repo owner/project \
  --title "Document the deployment procedure" \
  --body-file /tmp/issue-body.md \
  --label documentation
```

Close an issue after confirming the requested external change:

```sh
sc issue close 42 --provider forgejo --repo owner/project
```

Inspect a pull request:

```sh
sc pr view 17 --provider forgejo --repo owner/project
sc pr diff 17 --provider forgejo --repo owner/project
sc pr checks 17 --provider forgejo --repo owner/project
```

Open a pull request after the branch has been pushed:

```sh
sc pr create \
  --provider forgejo \
  --repo owner/project \
  --base main \
  --head codex/source-control \
  --title "feat: add normalized source-control workflow" \
  --body-file /tmp/pr-body.md
```

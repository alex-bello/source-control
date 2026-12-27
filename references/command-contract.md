# Command contract

Run the installed Go CLI as:

```sh
sc [global options] <resource> <action> [arguments]
```

The source is in `go/`. From a checkout, `scripts/sc` builds and runs the Go
CLI while preserving the caller’s working directory. A standalone `sc` release
binary requires Git for Git-native operations, but does not require Go, Node,
`gh`, or `tea` at runtime.

## Provider and authentication

Provider flags are command-specific and appear after the subcommand. Commands
that access a repository require `--provider github|forgejo` and
`--repo OWNER/NAME`. `provider` and `capabilities` can detect a provider and
repository from Git remote `origin`; use `--remote NAME` to select another
remote or pass `--provider` and `--repo` explicitly. Automatic detection
recognizes GitHub remotes and probes other hosts for Forgejo’s version
endpoint.

Use `sc auth login --provider github` or
`sc auth login --provider forgejo --host HOST` to store credentials in the
operating system credential store. Login reads the token from stdin. For
noninteractive commands, set `GITHUB_TOKEN` or `GH_TOKEN` for GitHub, or
`FORGEJO_TOKEN` for Forgejo. The CLI does not import credentials from `gh` or
`tea` and does not persist environment-provided tokens.

## Commands

| Command | Required arguments | Optional arguments |
| --- | --- | --- |
| `provider` | none | `--provider github\|forgejo`, `--repo`, `--remote` |
| `capabilities` | none | `--provider github\|forgejo`, `--repo`, `--remote` |
| `auth login` | `--provider` | `--host`, `--repo`; token on stdin |
| `auth logout` | `--provider` | `--host`, `--repo` |
| `auth status` | `--provider` | `--host`, `--repo` |
| `repo view` | `--provider`, `--repo` | `--host` |
| `label list` | `--provider`, `--repo` | `--host`, `--scope repo\|org\|all`, `--limit N` |
| `label create` | `--provider`, `--repo`, `--name TEXT` | `--host`, `--color HEX`, `--description TEXT` |
| `label delete` | `--provider`, `--repo`, `--id LABEL_ID` | `--host` |
| `issue list` | `--provider`, `--repo` | `--host`, `--state open\|closed\|all`, repeated `--label NAME`, `--limit N` |
| `issue view` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `issue comments` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `issue create` | `--provider`, `--repo`, `--title TEXT`, `--body-file PATH` | `--host`, repeated `--label NAME` |
| `issue edit` | `NUMBER`, `--provider`, `--repo` | `--host`, `--body-file PATH`, repeated `--add-label NAME`, repeated `--remove-label NAME` |
| `issue remove-label` | `NUMBER`, `--provider`, `--repo`, `--id LABEL_ID` | `--host` |
| `issue close` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `issue comment` | `NUMBER`, `--provider`, `--repo`, `--body-file PATH` | `--host` |
| `pr list` | `--provider`, `--repo` | `--host`, `--state open\|closed\|all`, `--limit N` |
| `pr view` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr comments` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr edit` | `NUMBER`, `--provider`, `--repo` | `--host`, `--title TEXT`, `--body-file PATH` |
| `pr diff` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr checks` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr create` | `--provider`, `--repo`, `--base BRANCH`, `--head BRANCH`, `--title TEXT`, `--body-file PATH` | `--host`, `--draft`, repeated `--label NAME` |
| `pr comment` | `NUMBER`, `--provider`, `--repo`, `--body-file PATH` | `--host` |
| `pr ready` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr checkout` | `NUMBER`, `--provider`, `--repo` | `--host` |
| `pr merge` | `NUMBER`, `--provider`, `--repo`, `--method merge\|squash\|rebase`, `--yes` | `--host`; requires `SC_ALLOW_DESTRUCTIVE=1` |
| `pr close` | `NUMBER`, `--provider`, `--repo`, `--yes` | `--host`; requires `SC_ALLOW_DESTRUCTIVE=1` |
| `release create` | `--provider`, `--repo`, `--tag TAG`, `--title TEXT`, `--notes-file PATH`, `--yes` | `--host`, `--draft`, `--prerelease`; requires `SC_ALLOW_DESTRUCTIVE=1` |

Successful commands write one normalized JSON object to stdout. Diagnostics go
to stderr. Provider-specific objects are not exposed. Fields unavailable from
a provider are `null` or omitted. Every returned issue or pull request includes
the provider, operation, repository, and normalized item data.

Issue and label list limits cap results after applying the requested filters.
Label additions and removals resolve names against the full set of labels
assignable to the repository and verify the resulting label set. Forgejo label
IDs are positive integers; GitHub label IDs use the provider’s `LA_` form.

`pr checks` returns normalized check rows. GitHub exposes individual check
runs; Forgejo exposes the pull request’s available CI data, so consumers must
tolerate absent detail fields. Provider capability output reports operations
that differ between GitHub and Forgejo.

## Exit codes

| Code | Meaning | Recovery |
| --- | --- | --- |
| `0` | Success | none |
| `2` | Invalid command or arguments | correct the invocation |
| `3` | Provider or repository could not be detected | pass `--provider` and/or `--repo` |
| `4` | Unsupported provider operation | report the capability gap |
| `5` | Required executable or file is missing | install/configure it or correct the path |
| `6` | Authentication failed | authenticate with `sc auth login` or provide a token environment variable |
| `7` | Provider operation failed | inspect the safe diagnostic and provider availability |
| `8` | Provider response could not be normalized | report the incompatible response |
| `9` | Version or compatibility error | follow the diagnostic guidance |

## Redaction

`sc` redacts sensitive environment values and credential patterns in stdout and
stderr. It also redacts the contents of files passed with `--body-file` or
`--notes-file` from diagnostics. Never write a `[redacted]` marker back to the
provider unless it is literal intended content. URL credentials, token query
parameters, GitHub token prefixes, and `Bearer` values are always redacted.

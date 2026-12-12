# Command contract

Run provider commands as:

```sh
scripts/sc [global options] <resource> <action> [arguments]
```

The source is `src/cli.ts`. `scripts/sc` is its generated Node-compatible
bundle and remains the installed-skill entry point. From the repository root,
run `pnpm run sc:build` to regenerate that bundle and build the host-specific
standalone `dist/sc` executable. `pnpm run sc:dev -- <arguments>` runs the
TypeScript source with Bun; `./dist/sc <arguments>` runs the built binary.
The standalone binary still requires `git`, `gh`, or `tea` on `PATH` for
operations that use those tools. `sc --help` and `sc --version` do not require
a Git repository or provider executable.

### Native tool versions

Before its first native call for a provider, `sc` runs `tea --version` or
`gh --version` (once per invocation, only for the provider in use) and compares
the numeric semantic version with the minimum: `tea` 0.15.0 and `gh` 2.57.0.
ANSI escapes are stripped; pre-release and build suffixes are accepted, and a
pre-release sorts below its own release. Provider detection and `sc provider`
or `sc capabilities` never fail on an old tool; they report it instead.

- Tool older than the minimum: exit `9`; stderr names the tool, installed
  version, minimum, symptom, and fix.
- Tool present but its version cannot be determined (unrecognized output or a
  failing `--version`): exit `9` with a "could not determine" message.
- Tool absent: exit `5`, as for any missing executable.
- `SC_SKIP_VERSION_CHECK=1` skips the check and writes a one-line warning to
  stderr. It does not mask a missing tool.

`provider`, `capabilities`, and `auth status` add an additive `tool` object:
`{"tool":"tea","version":"0.15.1","minimum":"0.15.0","supported":true}`.
`version` and `supported` are `null` when the tool is absent or unparseable.

Global options must precede the resource:

| Option | Meaning |
| --- | --- |
| `--provider auto\|forgejo\|github` | Override provider detection |
| `--repo OWNER/NAME` | Target a repository other than the current repository |
| `--remote NAME` | Select the Git remote used for detection; default `origin` |
| `--limit N` | Maximum list results; default `30`, maximum `100` |

## Commands

| Command | Required arguments | Optional arguments |
| --- | --- | --- |
| `provider` | none | none |
| `capabilities` | none | none |
| `auth status` | none | none |
| `repo view` | none | none |
| `label list` | none | none |
| `label create` | `--name TEXT` | `--color HEX`, `--description TEXT` |
| `label delete` | `--id LABEL_ID` | none |
| `issue list` | none | `--state open\|closed\|all`, repeated `--label NAME` |
| `issue view` | `NUMBER` | none |
| `issue comments` | `NUMBER` | none |
| `issue create` | `--title TEXT`, `--body-file PATH` | repeated `--label NAME` |
| `issue edit` | `NUMBER` | `--body-file PATH`, `--allow-redacted`, repeated `--add-label NAME`, repeated `--remove-label NAME` |
| `issue remove-label` | `NUMBER`, `--id LABEL_ID` | none |
| `issue close` | `NUMBER` | none |
| `issue comment` | `NUMBER`, `--body-file PATH` | `--allow-redacted` |
| `pr list` | none | `--state open\|closed\|all` |
| `pr view` | `NUMBER` | none |
| `pr comments` | `NUMBER` | none |
| `pr edit` | `NUMBER`, `--body-file PATH` | `--allow-redacted` |
| `pr diff` | `NUMBER` | none |
| `pr checks` | `NUMBER` | none |
| `pr create` | `--base BRANCH`, `--head BRANCH`, `--title TEXT`, `--body-file PATH` | `--draft`, repeated `--label NAME` |
| `pr comment` | `NUMBER`, `--body-file PATH` | `--allow-redacted` |
| `pr ready` | `NUMBER` | none |
| `pr checkout` | `NUMBER` | none |

Forgejo `label create` defaults an omitted color to `808080`. A supplied color
must be a six-digit hexadecimal RGB value; an optional leading `#` is accepted
and removed before calling `tea`. After `tea` reports creation success, `sc`
checks the repository's paginated label list and only reports success when the
new label is visible. Forgejo label list and create commands use the same
repository target, including the repository detected from the current Git
remote.

`label delete --id LABEL_ID` and `issue remove-label NUMBER --id LABEL_ID`
require a resolved repository and search its complete label set. Forgejo label
deletion uses Tea's repository-scoped ID option. GitHub deletion and both
providers' issue detachment use native name-based commands only after resolving
the exact ID to a unique label name. The wrapper verifies deletion or detachment
with a follow-up read and reports success only when the selected ID is absent
and, for issue detachment, all other label IDs remain attached. GitHub label
resolution uses a 1000-item listing limit; reaching that limit is treated as
inconclusive. Forgejo resolution traverses all pages and fails if the page cap
is reached. IDs must use the provider's native format (Forgejo positive integer,
GitHub `LA_` identifier). Name-based `issue edit` label mutations preflight
duplicate names and fail before writing when a name maps to multiple labels.

Create, edit, close, comment, and draft-promotion commands are externally visible writes. Checkout
changes the local worktree. Use them only when the user's request authorizes the
effect.

### Forgejo pull-request comments

`pr comments NUMBER` invokes Tea as:

```text
tea comments list NUMBER --output json --limit 30 --page 1
```

The wrapper requests subsequent pages with the same command and an incremented
or provider-supplied `--page` value. Native array output remains supported; a
page shorter than 30 comments, an empty page, or the documented empty response
ends traversal. For deterministic pagination-aware integrations, the wrapper
also accepts this page envelope:

```json
{
  "comments": [],
  "pagination": { "next": 2 }
}
```

`pagination.next` must be `null` when there is no next page or a positive
integer page number. A repeated page reference ends traversal before that page
is fetched again. Missing or malformed pagination metadata, invalid page
numbers, or more than 100 pages fail conservatively with a safe diagnostic.

The Forgejo adapter supports these native response forms:

- A top-level JSON array containing comment objects. Tea may provide author,
  body, URL, and timestamp values using its native names (`author`/`user`,
  `body`/`content`, `url`/`html_url`, `createdAt`/`created`, and
  `updatedAt`/`updated`).
- Empty or whitespace-only output.
- A case-insensitive `No comments`, `No comments found`, or `No comments
  available` message, with an optional trailing `.` or `!`.

The wrapper returns the provider-neutral envelope shown below. Every comment
has the stable `id`, `author`, `body`, `url`, `createdAt`, and `updatedAt`
fields; an absent native value is represented as `null`. An empty response
returns `items: []` with exit status `0`.

```json
{
  "provider": "forgejo",
  "operation": "pr.comments",
  "repository": "owner/project",
  "number": 18,
  "items": [
    {
      "id": 19,
      "author": "alex",
      "body": "Looks good",
      "url": "https://forge.example/owner/project/pulls/18#issuecomment-19",
      "createdAt": "2026-09-14T05:30:00Z",
      "updatedAt": "2026-09-14T05:31:00Z"
    }
  ]
}
```

Malformed JSON, a non-array/non-envelope JSON value, or malformed pagination
metadata is a normalization failure (exit status `8`). The diagnostic
identifies the `pr.comments` operation, expected response shape, and a safe
remediation to check the provider capability and fixture against this
contract. It does not print the raw native output, credentials, or
authenticated URLs. For example:

```text
sc: could not normalize pr.comments output: expected a JSON array or empty output; safe remediation: check the provider capability and fixture against the source-control command contract
```

The compatibility boundary is covered by
`tests/fixtures/forgejo-pr-comments-populated.json`,
`tests/fixtures/forgejo-pr-comments-empty.txt`, and
`tests/fixtures/forgejo-pr-comments-malformed.json`. Run the focused checks
with:

```sh
node --test --test-name-pattern="Forgejo pull-request comment" skills/source-control/tests/sc.test.mjs
```

## Output

The wrapper writes exactly one JSON object to stdout:

```json
{
  "provider": "github",
  "operation": "issue.list",
  "repository": "owner/name",
  "items": []
}
```

Common item fields are `number`, `title`, `body`, `state`, `author`, `url`,
`labels`, `createdAt`, and `updatedAt`. Fields unavailable from a provider are
`null` or omitted. Provider-specific response objects are not exposed.

Forgejo `pr.list` requests draft metadata when Tea supports the `draft` list
field. Tea 0.14.1's supported pull fields do not include `draft`, so if Tea
explicitly rejects that field as invalid, the wrapper retries the list without
it. Other Tea failures are returned normally. Draft status then normalizes to
`null`, while any other fields returned by Tea are retained.

Forgejo `repo.view` uses `tea repos list` with owner-scoped pagination to find
the exact repository. Tea 0.15.1's supported repository fields do not include
`private` or a default branch. The wrapper checks the exact repository against
`tea repos search --private true` and `--private false`; visibility is
`"private"` or `"public"` only when exactly one filtered search returns it.
If neither or both searches return the exact repository and the list result has
no boolean `private` field, `visibility` is `null`. `defaultBranch` is `null`
when Tea does not return `default_branch` or `defaultBranch`. The direct
`tea repos OWNER/NAME --output json` detail command was verified to print a
human-readable view, not structured JSON. Tea 0.15.1 was checked on
2026-09-28; it has no structured repository command that reports the default
branch.

Forgejo `repo.view` therefore returns `visibility` as a string or `null`, and
`defaultBranch` as a string or `null`. The list command only covers
repositories the configured Tea login can access; an inaccessible repository
is reported as not found after the supported listing pages are exhausted.

`pr diff` is JSON with a `diff` string. `auth status` contains
`authenticated`. Edit and comment operations contain `success` and, when the
native CLI returns one, `url`. Issue close contains `number` and `success`.

Forgejo `issue.create` guarantees `number`, `success: true`, and the canonical
Forgejo `url`. Tea does not expose structured output for issue creation, so the
wrapper accepts only the final output line as the created URL, validates that
it identifies an issue in the target repository, and verifies its number,
title, and URL with a structured issue read before reporting success. Missing,
malformed, ambiguous, or mismatched output exits with code `8`. GitHub
`issue.create` preserves the v1 behavior of returning `success` and the native
URL when available; its issue number is not guaranteed.

`pr.create` returns the requested title, base, head, `state: "open"`, PR number,
and canonical `/pulls/<number>` URL. When native provider output is structured,
the wrapper uses its URL fields; otherwise it filters printed URLs to the target
repository's canonical PR routes on the detected provider host. GitHub accepts
`/pull/<number>`; Forgejo accepts `/pull/<number>` and `/pulls/<number>`. Issue,
tracker, comparison, documentation, and body URLs are ignored. Duplicate copies
of one canonical PR URL are accepted, while no usable candidate or multiple
distinct PR candidates exits with code `8`. The wrapper does not retry the
native create operation after a normalization failure.

`pr.ready` maps to `gh pr ready <number>` on GitHub and
`tea pulls edit <number> --ready` on Forgejo. It returns normalized provider,
repository, pull-request number, `success: true`, and URL data when the native
command provides it; otherwise it derives the canonical pull-request URL from
the detected remote host. Native failures propagate as exit code `7`, and an
unsupported provider operation returns exit code `4` with an actionable
diagnostic.

## Exit codes

| Code | Meaning | Recovery |
| --- | --- | --- |
| `0` | Success | none |
| `2` | Invalid command or arguments, including an edit or comment `--body-file` that contains `[redacted]` | correct the invocation; for a scrubbed body, restore the original text or pass `--allow-redacted` |
| `3` | Provider could not be detected | pass `--provider` |
| `4` | Unsupported operation or capability | report the limitation |
| `5` | Required executable or file is missing | install/configure it or correct the path |
| `6` | Authentication failed | authenticate the selected native CLI |
| `7` | Native CLI command failed | read stderr; do not fall back to a raw API |
| `8` | Native output could not be normalized | report the incompatible output |
| `9` | `tea` or `gh` is older than the supported minimum, or its version cannot be determined | upgrade the tool (for example `brew upgrade tea`) |

Diagnostics go to stderr. Credentials and authenticated remote URLs must never
be included in stdout.

## Redaction

`sc` replaces each of the following with `[redacted]` in stdout and stderr:

- **Environment values.** The value of an environment variable with a
  sensitive name (see below).
- **Body-file contents.** The contents of any file passed with `--body-file`.
- **Credential patterns.** User information in URLs (`https://user:pass@`),
  `access_token`, `auth`, `key`, `password`, `secret`, and `token` query
  parameters, GitHub token prefixes (`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`,
  `github_pat_`), and `Bearer` values. These match by pattern, so they are
  redacted whatever their length.

A variable name is split into words on `_` and other non-alphanumeric
characters and compared case-insensitively. It is sensitive when a word:

- contains `token`, `secret`, `password`, `credential`, or `privatekey`
  (`API_TOKENS`, `GITHUBTOKEN`, `PASSWORDS`, `PRIVATEKEY`);
- is `private` followed by the word `key` or `keys` (`MY_PRIVATE_KEY`); or
- is `auth` on its own, ends a fused word in `auth` other than `oauth`
  (`BASICAUTH`), or is `auth` with one of the suffixes `s`, `orization`,
  `orisation`, `entication`, `key`, `header`, or `cookie`
  (`AUTHORIZATION`, `AUTHKEY`).

`USE_LOCAL_OAUTH`, `MYOAUTH`, and `GIT_AUTHOR_NAME` are not sensitive.

An environment value or body-file content is registered only if, after
surrounding whitespace is trimmed:

- it is at least 8 characters long (`MIN_SENSITIVE_VALUE_LENGTH`);
- it is not a flag-like value: `0`, `1`, `true`, `false`, `yes`, `no`, `on`,
  or `off` (case-insensitive); and
- it is not a filesystem or socket path without whitespace: it does not start
  with `/`, `~/`, `./`, `../`, or a drive letter such as `C:\`.

A registered value is replaced verbatim wherever it occurs. Without these
rules, a flag such as `CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH=1` would replace
every `1` in every result, and a socket path such as `SSH_AUTH_SOCK` would be
hidden wherever it appeared.

### Write-back guard

`issue edit`, `pr edit`, `issue comment`, and `pr comment` refuse a
`--body-file` that contains the literal text `[redacted]`. They exit with
code `2` before calling `tea` or `gh`, so text scrubbed during a
read-modify-write cycle is never stored on the server in place of the
original. Restore the original text, or pass `--allow-redacted` when the marker
is meant to be part of the body (for example, a quoted excerpt of scrubbed
output). `issue create` and `pr create` do not apply this guard.

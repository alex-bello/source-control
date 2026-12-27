---
name: source-control
version: 2.0.0
description: Use Git for local source-control operations and one deterministic command interface for Forgejo and GitHub repository, issue, and pull-request operations. Use when an agent needs to inspect repository state, manage branches, list or view issues and pull requests, read comments or diffs, check CI, create, edit, or close an issue or pull request, comment, or check out a pull request.
---

# Source control

Use native `git` for operations built into Git. Use the Go-based `sc` CLI for
provider operations; it calls GitHub and Forgejo APIs directly and returns
normalized JSON. Installed users run the standalone `sc` binary. In a source
checkout, `scripts/sc` is a Go-backed development wrapper and requires Go.
Build the binary from the repository root with
`go -C go build -o go/bin/sc ./cmd/sc`. The installed binary does not require
Go, `gh`, or `tea` at runtime; Git is required for Git-native operations.
`sc --help` and `sc --version` do not require provider configuration.

`provider` and `capabilities` can detect GitHub or Forgejo from the current
repository. Resource operations such as `issue view` and `pr list` require
`--provider github|forgejo` and `--repo OWNER/NAME` on the operation.

## Prerequisites

The CLI owns provider authentication. Use `sc auth login` to store a token in
the operating system credential store, or provide `GITHUB_TOKEN`/`GH_TOKEN`
for GitHub and `FORGEJO_TOKEN` for Forgejo. It does not import credentials
from `gh` or `tea`.

Git-native operations include status, diff, log, show, remotes, fetch, pull,
push, branch creation/listing, switch/checkout, add, commit, merge, rebase,
and tags. `sc` is for provider metadata and collaboration operations
such as issues, labels, pull requests, checks, and comments.

Use `sc issue edit <number> --provider forgejo --repo OWNER/NAME
--add-label <name>` and `--remove-label <name>` for label mutations. Repeat
either option for multiple labels; the CLI validates requested label names
before calling the provider API.

Use `sc label delete --provider forgejo --repo OWNER/NAME --id <label-id>` to
delete one repository label and `sc issue remove-label <number> --provider
forgejo --repo OWNER/NAME --id <label-id>` to detach one label ID from an
issue. Both commands resolve the complete label set in the same repository for
reads and writes. Name-based mutations require a unique exact name for the
selected ID, and success is reported only after a follow-up read verifies the
requested state.

Use `sc pr ready <number> --provider forgejo --repo OWNER/NAME` to promote a
draft pull request. The
provider-neutral operation updates the pull request through the selected
provider API, then returns normalized provider, repository, pull-request
number, success, and URL data. Call `sc pr view` after promotion and require
`draft: false` before reporting approval.

## Workflow

1. Run `sc provider` from the repository.
2. Run the narrowest read command that answers the request.
3. Read `references/command-contract.md` only when choosing arguments or
   interpreting failures.
4. Read `references/capability-matrix.md` only when an operation may differ
   between providers.
5. Before creating or changing anything visible to other people, confirm that
   the user requested that action. A request to inspect, diagnose, review, or
   summarize does not authorize a create or comment command.
6. Report the normalized result. Do not repeat a native CLI call merely to
   reformat its output.

## Rules

- Do not call provider APIs directly as a fallback when `sc` reports an
  unsupported operation. Explain the missing capability instead.
- Prefer `--body-file` over inline bodies. The CLI rejects interactive input.
- Output is scrubbed: values of environment variables with sensitive names
  (`*TOKEN*`, `*SECRET*`, `*PASSWORD*`, `*CREDENTIAL*`, `*PRIVATE_KEY*`, and
  whole-word `AUTH`), and `--body-file` contents, become `[redacted]`. Only
  values of at least 8 characters are scrubbed. Flag-like values (`0`, `1`,
  `true`, `false`, `yes`, `no`, `on`, `off`) and filesystem or socket paths
  never are. URL credentials, secret query parameters, GitHub tokens, and
  `Bearer` values are always scrubbed. See
  `references/command-contract.md#redaction`.
- Never write `[redacted]` back. `issue edit`, `pr edit`, `issue comment`, and
  `pr comment` exit `2` on a body file containing it. Restore the original
  text first, and pass `--allow-redacted` only when the marker is intended.
- Pass `--repo OWNER/NAME` when the target is not the current repository.
- Pass `--provider forgejo|github` when automatic detection is ambiguous.
- Treat `issue create`, `issue close`, `issue comment`, `pr create`, and `pr comment` as
  externally visible writes.
- Do not merge pull requests, delete, release, approve, reject, or resolve
  review threads with this skill. Those operations are outside the v1 contract.

## Verification

Use Git to create and switch local branches, then push them with Git before
using `sc pr create`. Pull-request checkout uses the existing
`pr checkout` operation because it
also fetches provider-hosted pull-request state.

Every successful command writes one JSON object to stdout. Verify that:

- `provider` is the expected provider;
- `operation` matches the requested operation;
- repository and item identifiers match the target; and
- write results contain a URL or an explicit success indication.

Exit code `0` means success. Other stable exit codes and recovery instructions
are documented in `references/command-contract.md`.

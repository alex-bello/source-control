# Go provider contract (v1)

This document describes the Go provider adapter seam implemented by the
standalone Go CLI. It is for people adding another provider adapter. The
interfaces and normalized types in [`internal/core/provider.go`](internal/core/provider.go)
and [`internal/core/pulls.go`](internal/core/pulls.go) are the contract source; the GitHub and Forgejo
adapters show current behavior. The CLI mapping below is included to connect
adapter methods to observable commands.

The public command contract is documented in
[`../references/command-contract.md`](../references/command-contract.md), and
the provider capability summary is in
[`../references/capability-matrix.md`](../references/capability-matrix.md).
The Go interfaces in this document define the implementation seam for both
providers.

## Adapter shape

The current provider ID values are `github` and `forgejo`. A provider adapter
implements `ProviderV1` and `OperationsV1`. Issue, pull-request, and release
operations are separate optional interfaces so an adapter may omit a group:

- `ProviderV1` — version, identity, and coarse capabilities.
- `OperationsV1` — embeds `ProviderV1`; authentication validation, repository
  view, and repository labels.
- `IssueOperationsV1` — issue and issue-comment operations.
- `PullRequestsV1` — pull-request operations.
- `ReleaseOperationsV1` — provider release creation.

The CLI currently constructs providers in `makeProvider` and accepts provider
IDs in `providerID`; adding an adapter also requires registering its ID and
factory there. The factory currently returns `OperationsV1`, then commands use
interface assertions for issue, pull-request, and release support.

All operation methods receive a `context.Context`, followed by owner and
repository as separate strings when repository scope is needed. Numbers are
positive provider issue or pull-request numbers. Inputs and returned values
must use the provider-neutral core types. Methods return Go `error` values;
there is no provider-independent typed error taxonomy at this interface
boundary.

## Core types and JSON fields

These JSON names are the field names emitted when the CLI serializes core
values. Empty strings and empty slices are generally serialized as values;
they are not implicitly converted to `null`. A field is nullable only where
its Go type or command envelope makes that explicit.

| Type | Fields and meaning |
| --- | --- |
| `ProviderIdentity` | `id` provider ID; `host` configured API host; optional `account`. |
| `CapabilitySet` | `repository`, `auth`, `labels`, `issues`, `pulls`, `pr_merge`, `pr_close`, and `release_create` booleans. |
| `Repository` | `full_name`, `url`, `private`. |
| `Label` | `id`, `name`, `color`, `description`, and optional `scope` (`repository` or `organization` for scoped lists). `id` is a string so native provider IDs can be represented. |
| `Issue` | `number` (int64), `title`, `body`, `state`, `author`, `url`, `labels` (names), `createdAt`, `updatedAt`. |
| `IssueComment` | `id` (int64), `body`, `author`, `url`, `createdAt`, `updatedAt`. |
| `PullRequest` | `number`, `title`, `body`, `state`, `author`, `url`, `labels` (names), `createdAt`, `updatedAt`, `base`, `head`, `draft`, `mergeable`. `draft` and `mergeable` are `*bool` and can be JSON `null` when unknown. |
| `PullRequestComment` | `id` (string), `author`, `body`, `url`, `created_at`, `updated_at`. |
| `PullRequestCheck` | `name`, `state`, `url`, optional `workflow` (omitted when empty). |
| `ReleaseCreateInput` | Internal request fields `TagName`, `Title`, `Notes`, `Draft`, and `Prerelease`. Notes are supplied to the provider but omitted from CLI output. |
| `ProviderRelease` | Normalized `tag_name`, `title`, `notes`, `url`, `draft`, and `prerelease` fields returned by the adapter after verification. |
| `IssueFilter` | Internal inputs `State`, `Limit`, `Page`, and any-of `Labels`; there are no JSON tags. `Limit` is the maximum returned result count. |
| `IssueInput` | Internal inputs `Title`, `Body`, `Labels`, `HasTitle`, `HasBody`; the `Has*` fields distinguish an omitted edit field from an explicitly supplied empty value. |
| `PullRequestInput` | `title`, `body`, `head`, `base`, `draft`, `labels`. |
| `PullRequestEdit` | Internal inputs `Title` and optional `Body` pointer. |

`CredentialStore` is a separate CLI persistence seam, not a provider adapter
interface. Its methods are `Get(ctx, key) (string, error)`,
`Set(ctx, key, value) error`, and `Delete(ctx, key) error`.

Issue and pull-request timestamps are normalized by adapters as RFC3339-like
strings. The core types do not declare a timestamp type or document a
zero-value policy. Note the current JSON casing difference: issue comment
timestamps use `createdAt`/`updatedAt`, while pull-request comment timestamps
use `created_at`/`updated_at`.

## Provider interfaces

`ctx` below is the caller's context. `owner` and `repo` are the repository
owner and name. Results are normalized core values, not raw provider SDK
objects.

### `ProviderV1`

| Method | Inputs | Result |
| --- | --- | --- |
| `ContractVersion() int` | none | Current adapter contract version; v1 is `1`. |
| `Identity() ProviderIdentity` | none | Provider ID and host, with account when known. |
| `Capabilities(ctx) (CapabilitySet, error)` | Context | Support flags. Current GitHub and Forgejo adapters return all implemented operation flags as `true`. |

### `OperationsV1`

| Method | Inputs | Result |
| --- | --- | --- |
| `ValidateToken(ctx) (string, error)` | Context | Authenticated account/login name. |
| `GetRepository(ctx, owner, repo) (Repository, error)` | Repository identity | Normalized repository name, URL, and privacy boolean. |
| `ListLabels(ctx, owner, repo) ([]Label, error)` | Repository identity | All repository labels, paginated by current adapters. |
| `ListScopedLabels(ctx, owner, repo, scope) ([]Label, error)` | Scope is `repo`, `org`, or `all` | Selected labels with `scope` set to `repository` or `organization`; `all` returns repository labels first. GitHub organization scope is empty. Forgejo treats a not-found organization label collection as empty and propagates other failures. |
| `ListScopedLabelsLimited(ctx, owner, repo, scope, limit) ([]Label, error)` | Scope is `repo`, `org`, or `all`; limit is 1–100 | A result-limited user-facing list. The separate complete `ListScopedLabels` path remains available for mutation preflight. |
| `CreateLabel(ctx, owner, repo, label) (Label, error)` | Repository identity and `Label` (adapter uses name, color, description) | Created normalized label. |
| `DeleteLabel(ctx, owner, repo, name) error` | Repository identity and label name | `nil` on provider success; otherwise an error. |

### `IssueOperationsV1`

| Method | Inputs | Result |
| --- | --- | --- |
| `ListIssues(ctx, owner, repo, filter) ([]Issue, error)` | `IssueFilter` | All matching normalized issues after adapter pagination. Pull requests returned by provider issue endpoints are excluded. |
| `GetIssue(ctx, owner, repo, number) (Issue, error)` | Positive int64 issue number | One normalized issue. |
| `CreateIssue(ctx, owner, repo, input) (Issue, error)` | `IssueInput`; CLI supplies title, body, and labels | Created normalized issue. Adapters resolve every requested label name against complete assignable repository and organization labels before writing, reject missing or ambiguous names, and verify requested labels on the created issue. |
| `EditIssue(ctx, owner, repo, number, input) (Issue, error)` | Issue number and `IssueInput`; `HasTitle`/`HasBody` identify requested fields | Updated normalized issue. |
| `SetIssueState(ctx, owner, repo, number, state) (Issue, error)` | Issue number and state string | Updated normalized issue. CLI currently calls this with `closed` for `issue close`; the interface does not define allowed values. |
| `ListIssueComments(ctx, owner, repo, number, filter) ([]IssueComment, error)` | Issue number and `IssueFilter` | Normalized comments, paginated by adapter. |
| `CreateIssueComment(ctx, owner, repo, number, body) (IssueComment, error)` | Issue number and comment body | Created normalized comment. |
| `AddIssueLabel(ctx, owner, repo, number, label) error` | Issue number and label string | `nil` only after unique resolution across complete assignable label inventories and read-back confirms exactly the requested label was added without changing unrelated labels. |
| `RemoveIssueLabel(ctx, owner, repo, number, label) error` | Issue number and label string/ID | `nil` only after read-back confirms exactly the requested label was removed and unrelated labels remain unchanged. |

The CLI list commands `issue list`, `pr list`, and `label list` accept
`--limit` from 1 through 100, defaulting to 30. This is a maximum result count,
not a provider page size. Issue label filters keep “any requested label”
semantics and are applied before the cap; adapters continue pagination until
the cap is met or results are exhausted. `issue comments` passes a limit of 100. `issue edit` currently
uses the interface to replace a body and apply label additions/removals; it
does not expose title editing. `issue close` maps to `SetIssueState(...,
"closed")`.

### `PullRequestsV1`

| Method | Inputs | Result |
| --- | --- | --- |
| `ListPullRequests(ctx, owner, repo, state) ([]PullRequest, error)` | State string; adapters default empty state to `open` | All normalized pull requests after adapter pagination. Forgejo validates `open`, `closed`, or `all`; the interface itself does not define the enum. |
| `GetPullRequest(ctx, owner, repo, number) (PullRequest, error)` | Positive int number | One normalized pull request. |
| `EditPullRequest(ctx, owner, repo, number, edit) (PullRequest, error)` | `PullRequestEdit` | Updated normalized pull request. Empty title is treated as not supplied by current adapters; body is a pointer. |
| `CreatePullRequest(ctx, owner, repo, input) (PullRequest, error)` | `PullRequestInput` | Created normalized pull request. GitHub applies requested labels after creation; Forgejo resolves labels during creation. |
| `ListPullRequestComments(ctx, owner, repo, number) ([]PullRequestComment, error)` | Pull-request number | All normalized comments. GitHub uses the issues comments endpoint; Forgejo calls the repository issue-comments API for the PR. |
| `CreatePullRequestComment(ctx, owner, repo, number, body) (PullRequestComment, error)` | Pull-request number and body | Created normalized comment. |
| `GetPullRequestDiff(ctx, owner, repo, number) (string, error)` | Pull-request number | Diff text. |
| `ListPullRequestChecks(ctx, owner, repo, number) ([]PullRequestCheck, error)` | Pull-request number | Normalized check/status rows. Detail differs by provider. |
| `MarkPullRequestReady(ctx, owner, repo, number) error` | Pull-request number | `nil` after the adapter's promotion path; otherwise an error. |

## Go CLI command mapping

Every command writes one JSON object to stdout on success. Its envelope is
command-specific; the operation method's result is not necessarily emitted
directly. Errors are written as safe diagnostics to stderr, with a nonzero
exit code.

| Go command | Provider method(s) | Successful JSON shape |
| --- | --- | --- |
| `capabilities --provider ID` | None today; flags are hard-coded in the CLI. | `{"provider":"ID","capabilities":{"repository":true,"auth":true,"labels":true,"issues":true,"pulls":true,"pr_merge":true,"pr_close":true,"release_create":true}}` |
| `auth login --provider ID [--host HOST]` | `ValidateToken`; CLI reads the token from stdin and stores it in `CredentialStore`. | `provider`, `host`, `account`, `authenticated:true`. |
| `auth status --provider ID [--host HOST]` | `ValidateToken` when a credential is found. | `provider`, `host`, `account`, `authenticated`, and `credential_source`; without a credential, `authenticated:false`. |
| `auth logout --provider ID [--host HOST]` | None for provider APIs; CLI deletes from `CredentialStore` and reports any environment credential that remains. | `provider`, `host`, and either `authenticated:false` or `environment_credential_remains:true`, `credential_source`, and `authentication_validity:"unknown"`. |
| `repo view --repo OWNER/NAME` | `GetRepository` | `provider`, `operation:"repo.view"`, `repository`, `data: Repository`. |
| `label list --repo OWNER/NAME [--scope repo\|org\|all] [--limit N]` | `ListScopedLabelsLimited` | `provider`, `operation:"label.list"`, `repository`, `items: Label[]`; scope defaults to `all`, limit defaults to 30 and has a maximum of 100. Mutation preflight still reads the full inventory. |
| `label create --name NAME [--color HEX] [--description TEXT]` | `CreateLabel` | `provider`, `operation:"label.create"`, `repository`, `data: Label`. |
| `label delete --name NAME` | `DeleteLabel` | `provider`, `operation:"label.delete"`, `repository`, `data:{name,success:true}`. |
| `issue list [--state open\|closed\|all] [--label NAME...] [--limit N]` | `ListIssues` | `provider`, `operation:"issue.list"`, `repository`, `items: Issue[]`; default 30, maximum 100. |
| `issue view NUMBER` | `GetIssue` | `provider`, `operation:"issue.view"`, `repository`, `item: Issue`. |
| `issue comments NUMBER` | `ListIssueComments` | `provider`, `operation:"issue.comments"`, `repository`, `number`, `items: IssueComment[]`. |
| `issue create --title TEXT --body-file PATH [--label NAME...]` | `CreateIssue` | `provider`, `operation:"issue.create"`, `repository`, `number`, `success:true`, `url`. |
| `issue edit NUMBER [--body-file PATH] [--add-label NAME...] [--remove-label NAME...]` | `EditIssue`, `AddIssueLabel`, `RemoveIssueLabel`, then `GetIssue` to verify | `provider`, `operation:"issue.edit"`, `repository`, `number`, `success:true`, optional `url`. |
| `issue close NUMBER` | `SetIssueState(...,"closed")` | `provider`, `operation:"issue.close"`, `repository`, `number`, `success:true`, optional `url`. |
| `issue remove-label NUMBER --id LABEL_ID` | `RemoveIssueLabel` | `provider`, `operation:"issue.remove-label"`, `repository`, `number`, `success:true`. |
| `issue comment NUMBER --body-file PATH` | `CreateIssueComment` | `provider`, `operation:"issue.comment"`, `repository`, `number`, `success:true`, `url`. |
| `pr list [--state open\|closed\|all] [--limit N]` | `ListPullRequests` | `provider`, `operation:"pr.list"`, `repository`, `items: PullRequest[]`; default 30, maximum 100. |
| `pr view NUMBER` | `GetPullRequest` | `provider`, `operation:"pr.view"`, `repository`, `item: PullRequest`. |
| `pr comments NUMBER` | `ListPullRequestComments` | `provider`, `operation:"pr.comments"`, `repository`, `number`, `items: PullRequestComment[]`. |
| `pr diff NUMBER` | `GetPullRequestDiff` | `provider`, `operation:"pr.diff"`, `repository`, `number`, `diff: string`. |
| `pr checks NUMBER` | `ListPullRequestChecks` | `provider`, `operation:"pr.checks"`, `repository`, `number`, `items: PullRequestCheck[]`. |
| `pr edit NUMBER --body-file PATH [--title TEXT]` | `EditPullRequest` | `provider`, `operation:"pr.edit"`, `repository`, `number`, `success:true`, `url`. |
| `pr create --base BRANCH --head BRANCH --title TEXT --body-file PATH [--draft] [--label NAME...]` | `CreatePullRequest` | `provider`, `operation:"pr.create"`, `repository`, `success:true`, `number`, `url`, `title`, `base`, `head`, `state:"open"`. |
| `pr comment NUMBER --body-file PATH` | `CreatePullRequestComment` | `provider`, `operation:"pr.comment"`, `repository`, `number`, `success:true`, `url`. |
| `pr ready NUMBER` | `MarkPullRequestReady`, then `GetPullRequest` to verify | `provider`, `operation:"pr.ready"`, `repository`, `number`, `success:true`, `url`. |
| `pr merge NUMBER --method merge|squash|rebase --yes` | `PullRequestMutationsV1.MergePullRequest`, then `GetPullRequest` to verify | `provider`, `operation:"pr.merge"`, `repository`, `number`, `success:true`, `url`. Requires `SC_ALLOW_DESTRUCTIVE=1` and `--yes` before provider access. |
| `pr close NUMBER --yes` | `PullRequestMutationsV1.ClosePullRequest`, then `GetPullRequest` to verify | `provider`, `operation:"pr.close"`, `repository`, `number`, `success:true`, `url`. Requires `SC_ALLOW_DESTRUCTIVE=1` and `--yes` before provider access. |
| `release create --tag TAG --title TEXT --notes-file PATH [--draft] [--prerelease] --yes` | `ReleaseOperationsV1.CreateRelease` | `provider`, `operation:"release.create"`, `repository`, `success:true`, `tag`, `title`, `draft`, `prerelease`, `url`. Requires `SC_ALLOW_DESTRUCTIVE=1` and `--yes` before provider access. Notes are read and validated locally before provider access and omitted from output. Provider results are checked against the requested fields before reporting success. |
| `pr checkout NUMBER` | `GetPullRequest` for verification; checkout itself is CLI/local Git work | `provider`, `operation:"pr.checkout"`, `repository`, `number`, `success:true`. |

`--provider`, `--host`, and `--repo` are CLI routing/credential inputs, not
arguments passed as a single object to provider methods. The CLI resolves the
owner and repository name from `OWNER/NAME`, obtains credentials from the
environment or `CredentialStore`, and constructs the adapter before invoking
operations.

## Current adapter differences and gaps

These are observations about this v1 implementation, not requirements for a
new adapter to copy where doing so would be unsafe or impossible. The current
contract does not settle the behavior marked as a gap.

| Area | Current behavior / gap |
| --- | --- |
| Capabilities | `CapabilitySet` exposes eight broad booleans for repository, auth, labels, issues, pull requests, pull-request merge, pull-request close, and provider release creation. Both built-in adapters return all eight as `true`. The CLI currently reports the same broad set from a hard-coded value and adds `details.scoped_labels` plus `details.list_limits` (default 30, maximum 100); it does not derive output from the selected adapter. Both adapters implement the merge/close operations added in #53 and release creation added in #54. |
| Optional operation groups | The CLI checks whether the adapter implements the whole issue, pull-request, or release interface. There is no per-method capability declaration. |
| Pagination | Issue and issue-comment methods accept `IssueFilter`; PR list takes only a state string; PR comments and labels have no filter argument. Adapters pick page sizes and generally traverse pages internally. The meaning of `Limit` as maximum result count versus page size is not formalized. |
| Context cancellation | GitHub calls generally pass `ctx`. Several Forgejo SDK methods ignore the supplied context because the SDK methods do not accept one. Forgejo pull-request comments use a context-aware HTTP request. Do not assume uniform cancellation from the interface alone. |
| Label identity | `Label.ID` is a string, but GitHub `ListLabels` returns a decimal ID while GitHub `CreateLabel` currently returns a node ID. Forgejo uses decimal IDs. This is inconsistent for one provider. |
| Output conventions | Issue command envelopes use `item`/`items` or `data` depending on command. Issue comments serialize camel-case timestamps; pull-request comments use snake-case timestamps. Keep method results distinct from these CLI envelopes. |
| Draft and checks | GitHub reports draft as provider metadata; Forgejo infers draft from configured WIP title prefixes and promotes by removing the prefix. GitHub checks list check runs; Forgejo maps combined status rows. `draft`, `mergeable`, and some check details may be unknown or provider-specific. |
| Errors | Provider methods return generic `error`. Adapters often replace native errors with a safe generic message, while the CLI maps operation failures to `core.Error` kinds. The interface does not standardize not-found, unsupported, retryable, rate-limit, or cancellation errors. |
| Registration | Provider IDs and construction are selected by CLI switches rather than a registration registry. A new adapter also requires CLI wiring changes. |

## Error and security expectations in current code

The core CLI error kinds are `usage`, `detection`, `unsupported`, `missing`,
`authentication`, `native`, `normalize`, and `version`, mapped to exit codes
2 through 9 (with 1 intentionally unused). Provider method errors are generally
wrapped at the CLI boundary; callers should not rely on provider SDK error
types surviving that boundary.

Adapters must not expose tokens or authenticated request details in
diagnostics. The current constructors accept an API host and token; host
validation allows HTTPS and loopback HTTP only. Credentials are managed by
the CLI's credential store/environment flow, not by provider operation
methods. The `CredentialStore` interface (`Get`, `Set`, `Delete`) is a CLI
seam and is not part of `ProviderV1`.

## Adding another adapter

1. Implement `ProviderV1` and `OperationsV1` using the normalized core types.
2. Implement `IssueOperationsV1` and/or `PullRequestsV1` when those operation
   groups are supported; partial support inside a group cannot currently be
   declared to the CLI.
3. Normalize provider data into the core field names and preserve unknown
   values where pointer/null semantics exist. Return empty slices for
   successful empty lists where consistent with current adapters.
4. Keep credentials and native error details out of logs and diagnostics.
5. Add the provider ID and constructor in the CLI's provider selection
   switches, and update command/interface tests and capability reporting as
   needed.
6. Update this document when the contract changes. Interface changes should
   use a deliberate contract-versioning decision rather than silently
   changing v1 semantics.

# Capability matrix

The v1 contract targets behavior confirmed for `tea` 0.15.1 (repository view
checked 2026-09-28) and `gh` 2.96. Minimum supported versions are `tea` 0.15.0 and `gh` 2.57.0
(see `SKILL.md`).

| Capability | Forgejo (`tea`) | GitHub (`gh`) |
| --- | --- | --- |
| Detect provider from Git remote | yes | yes |
| Authentication status | yes | yes |
| Repository view | yes; visibility may be `null` if Tea's explicit private/public search filters do not uniquely identify the repository; default branch is `null` when Tea does not report it | yes |
| Local branch creation, switching, fetch, and push | Git-native | Git-native |
| Issue list/view/comments | yes | yes |
| Issue create/edit/close/comment | yes | yes |
| Pull-request list/view/comments | yes | yes |
| Pull-request edit | yes | yes |
| Pull-request diff | yes | yes |
| Pull-request checks | from pull `ci` data | `pr checks` |
| Pull-request create/comment | yes | yes |
| Pull-request draft promotion (`pr ready`) | yes | yes |
| Pull-request close (human-only; gated, see below) | yes | yes |
| Pull-request checkout | yes | yes |
| Pull-request merge; issue delete; release | intentionally unsupported | intentionally unsupported |
| Review-thread mutation | intentionally unsupported | intentionally unsupported |

`pr close` refuses to run, with exit code 4 and before any native tool is
called, unless `SC_ALLOW_DESTRUCTIVE=1` is set and the invocation passes
`--yes`. `sc capabilities` reports `pr.close` as `true` only when the
environment variable is set. Agents must not use it.

`pr checks` cannot provide perfectly identical detail: GitHub exposes individual
check runs, while Forgejo's CLI exposes the pull request's CI data. Consumers
must use the normalized `name`, `state`, `url`, and `workflow` fields when
present and must tolerate absent fields.

Provider detection recognizes `github.com` as GitHub. Other hosts are treated as
Forgejo only when their hostname appears in `tea logins list --output json`.
Pass `--provider` for GitHub Enterprise, aliases, mirrors, or ambiguous remotes.

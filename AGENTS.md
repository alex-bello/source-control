# Agent instructions

## Running the `sc` CLI

When invoking the `sc` CLI, use elevated permissions for the command. This
applies to `scripts/sc`, `go -C go run ./cmd/sc`, `./go/bin/sc`, and any installed
`sc` command. In Codex, run it with `exec_command` using
`sandbox_permissions: "require_escalated"` and provide a brief justification
that the CLI may need to access GitHub or Forgejo tools and credentials outside
the sandbox. Do not run the CLI without elevated permissions.

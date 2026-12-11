# source-control

A reusable agent skill and TypeScript CLI for working with GitHub and Forgejo repositories, issues, and pull requests. It provides consistent JSON output while using the native git, gh, and tea tools, and ships as a portable Node.js CLI.

## Destructive operations

`sc pr close NUMBER` closes a pull request on GitHub (`gh pr close`) or Forgejo
(`tea pulls close`). It is for people, not agents, and needs two opt-ins:

```bash
SC_ALLOW_DESTRUCTIVE=1 scripts/sc pr close 123 --yes
```

Without both, `sc` exits 4, names what is missing, and calls no native tool.
`sc capabilities` reports `pr.close` as `true` only when `SC_ALLOW_DESTRUCTIVE=1`
is set.

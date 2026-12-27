# Capability matrix

`sc` uses direct GitHub and Forgejo API adapters. The provider contract lives
in [`go/PROVIDER_CONTRACT.md`](../go/PROVIDER_CONTRACT.md); this table
summarizes user-facing differences.

| Capability | Forgejo | GitHub |
| --- | --- | --- |
| Detect provider from Git remote | Probes `/api/v1/version`; pass `--provider forgejo` if unavailable | Recognizes GitHub remotes |
| Authentication | Direct API token; secure OS credential storage | Direct API token; secure OS credential storage |
| Repository view | Visibility may be `null` when the API omits it | Repository visibility and default branch are returned when available |
| Local branch creation, switching, fetch, and push | Git-native | Git-native |
| Issues, labels, comments | Supported | Supported |
| Pull requests, comments, diff, checks | Supported; checks use available pull-request CI data | Supported; checks expose individual check runs when available |
| Pull-request merge/close | Supported with destructive-operation gates | Supported with destructive-operation gates |
| Provider release creation | Supported with destructive-operation gates | Supported with destructive-operation gates |
| Runtime provider plugins | Not supported | Not supported |

Consumers should use normalized fields and tolerate absent provider details.
Capability output reports supported operations for the selected provider.

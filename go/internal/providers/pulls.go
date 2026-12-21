package providers

import (
	"git.dageniusal.top/operator/source-control/go/internal/core"
	"os"
	"strings"
)

var _ core.PullRequestsV1 = (*GitHub)(nil)
var _ core.PullRequestsV1 = (*Forgejo)(nil)

func wipPrefixes() []string {
	if configured := strings.TrimSpace(os.Getenv("SC_WIP_PREFIXES")); configured != "" {
		out := []string{}
		for _, prefix := range strings.Split(configured, ",") {
			if prefix = strings.TrimSpace(prefix); prefix != "" {
				out = append(out, prefix)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{"WIP:", "[WIP]"}
}
func hasWIPPrefix(title string) bool { _, found := removeWIPPrefix(title); return found }
func removeWIPPrefix(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	for _, prefix := range wipPrefixes() {
		if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(prefix)) {
			return strings.TrimSpace(trimmed[len(prefix):]), true
		}
	}
	return title, false
}

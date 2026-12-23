package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestListLimitDefaultsAreDocumented(t *testing.T) {
	for _, args := range [][]string{{"issue", "list", "--help"}, {"pr", "list", "--help"}, {"label", "list", "--help"}} {
		var out, stderr bytes.Buffer
		if code := Execute(args, &out, &stderr); code != 0 {
			t.Fatalf("%v: exit=%d %s", args, code, stderr.String())
		}
		if !strings.Contains(out.String(), "--limit") || !strings.Contains(out.String(), "default 30") {
			t.Errorf("%v missing limit default: %s", args, out.String())
		}
	}
}

func TestInvalidListLimitsFailBeforeProviderResolution(t *testing.T) {
	for _, command := range []string{"issue", "pr", "label"} {
		for _, limit := range []string{"0", "101", "-1"} {
			args := []string{command, "list", "--provider", "github", "--repo", "owner/repo", "--limit", limit}
			var out, stderr bytes.Buffer
			if code := Execute(args, &out, &stderr); code == 0 {
				t.Fatalf("%v unexpectedly succeeded", args)
			}
			if !strings.Contains(stderr.String(), "between 1 and 100") {
				t.Errorf("%v: %s", args, stderr.String())
			}
		}
	}
}

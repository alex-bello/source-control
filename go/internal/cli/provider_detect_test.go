package cli

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderCommandDetectsProviderAndRepositoryFromOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, remote, provider string
	}{
		{name: "GitHub HTTPS", remote: "https://github.com/acme/widget.git", provider: "github"},
		{name: "unknown SSH host", remote: "git@forge.example:acme/widget.git", provider: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workdir := t.TempDir()
			gitRun(t, workdir, "init")
			gitRun(t, workdir, "remote", "add", "origin", tc.remote)
			t.Chdir(workdir)

			var stdout, stderr bytes.Buffer
			code := Execute([]string{"provider"}, &stdout, &stderr)
			if tc.provider == "" {
				if code != 3 || !strings.Contains(stderr.String(), "--provider forgejo") {
					t.Fatalf("unknown host exit=%d stderr=%q", code, stderr.String())
				}
				return
			}
			if code != 0 {
				t.Fatalf("provider exit=%d stderr=%q", code, stderr.String())
			}
			var result struct {
				Provider   string `json:"provider"`
				Operation  string `json:"operation"`
				Repository string `json:"repository"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatalf("parse provider output: %v; output=%s", err, stdout.String())
			}
			if result.Provider != tc.provider || result.Operation != "provider" || result.Repository != "acme/widget" {
				t.Fatalf("provider result=%+v", result)
			}
		})
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Clean(dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Compare the normalized issue-list, issue-view, and issue-comments envelopes
// from the Go API adapter and TypeScript's native-tool adapter against the same
// provider fixture. Provider-specific transport details stay outside the
// comparison.
func TestDifferentialIssueOutputs(t *testing.T) {
	const issueJSON = `{"number":7,"title":"Example","body":"Body","state":"open","user":{"login":"alice"},"html_url":"https://github.com/owner/repo/issues/7","labels":[{"name":"bug"}],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
	const commentsJSON = `[{"id":3,"user":{"login":"bob"},"body":"Comment","html_url":"https://github.com/owner/repo/issues/7#issuecomment-3","created_at":"2026-01-03T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]`
	const commentsEnvelope = `{"number":7,"comments":[{"id":3,"user":{"login":"bob"},"body":"Comment","html_url":"https://github.com/owner/repo/issues/7#issuecomment-3","created_at":"2026-01-03T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v3/repos/owner/repo/issues/7/comments":
			_, _ = w.Write([]byte(commentsJSON))
		case r.URL.Path == "/api/v3/repos/owner/repo/issues/7":
			_, _ = w.Write([]byte(issueJSON))
		case r.URL.Path == "/api/v3/repos/owner/repo/issues":
			_, _ = w.Write([]byte("[" + issueJSON + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")

	stubDir := t.TempDir()
	gh := filepath.Join(stubDir, "gh")
	stub := "#!/bin/sh\ncase \"$1 $2\" in\n  'issue list') printf '%s\\n' '[" + issueJSON + "]' ;;\n  'issue view') case \"$*\" in *comments*) printf '%s\\n' '" + commentsEnvelope + "' ;; *) printf '%s\\n' '" + issueJSON + "' ;; esac ;;\n  *) exit 3 ;;\nesac\n"
	if err := os.WriteFile(gh, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"list", []string{"issue", "list", "--state", "all"}},
		{"view", []string{"issue", "view", "7"}},
		{"comments", []string{"issue", "comments", "7"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tsArgs := append([]string{"--provider", "github", "--repo", "owner/repo"}, tc.args...)
			command := exec.Command("node", append([]string{filepath.Join(repoRoot(t), "scripts", "sc")}, tsArgs...)...)
			command.Env = append(os.Environ(), "SC_SKIP_VERSION_CHECK=1", "PATH="+stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			tsRaw, err := command.Output()
			if err != nil {
				t.Fatalf("TypeScript CLI: %v", err)
			}

			goArgs := append([]string(nil), tc.args...)
			goArgs = append(goArgs, "--provider", "github", "--host", server.URL, "--repo", "owner/repo")
			var goOut, goErr bytes.Buffer
			if code := Execute(goArgs, &goOut, &goErr); code != 0 {
				t.Fatalf("Go CLI exit=%d stderr=%q", code, goErr.String())
			}

			var tsEnvelope, goEnvelope map[string]any
			if err := json.Unmarshal(tsRaw, &tsEnvelope); err != nil {
				t.Fatalf("parse TypeScript output: %v", err)
			}
			if err := json.Unmarshal(goOut.Bytes(), &goEnvelope); err != nil {
				t.Fatalf("parse Go output: %v", err)
			}
			for _, key := range []string{"provider", "operation", "repository"} {
				if !reflect.DeepEqual(tsEnvelope[key], goEnvelope[key]) {
					t.Errorf("%s envelope %s differs: TypeScript=%v Go=%v", tc.name, key, tsEnvelope[key], goEnvelope[key])
				}
			}
			for _, key := range []string{"items", "item", "number"} {
				if _, ok := tsEnvelope[key]; ok && !reflect.DeepEqual(tsEnvelope[key], goEnvelope[key]) {
					t.Errorf("%s normalized %s differs:\nTypeScript=%#v\nGo=%#v", tc.name, key, tsEnvelope[key], goEnvelope[key])
				}
			}
			if tsEnvelope["operation"] != "issue."+tc.name {
				t.Fatalf("unexpected TypeScript operation: %v", tsEnvelope["operation"])
			}
			if strings.TrimSpace(goErr.String()) != "" {
				t.Errorf("Go wrote unexpected diagnostics: %s", goErr.String())
			}
		})
	}
}

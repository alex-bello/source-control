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
	"testing"
)

// Issue create has a Go-only number field in the current contract; compare
// the shared success identity fields for create and exact normalized envelopes
// for edit, close, and comment.
func TestDifferentialIssueMutations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case path == "/api/v3/repos/owner/repo/issues" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"number":8,"title":"New","html_url":"https://github.com/owner/repo/issues/8"}`))
		case path == "/api/v3/repos/owner/repo/issues/7" && r.Method == http.MethodPatch:
			_, _ = w.Write([]byte(`{"number":7,"title":"Existing","html_url":"https://github.com/owner/repo/issues/7"}`))
		case path == "/api/v3/repos/owner/repo/issues/7" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"number":7,"title":"Existing","html_url":"https://github.com/owner/repo/issues/7"}`))
		case path == "/api/v3/repos/owner/repo/issues/7/comments" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":5,"html_url":"https://github.com/owner/repo/issues/7#issuecomment-5"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")

	bodyFile := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(bodyFile, []byte("Body"), 0o600); err != nil {
		t.Fatal(err)
	}
	stubDir := t.TempDir()
	gh := filepath.Join(stubDir, "gh")
	stub := "#!/bin/sh\ncase \"$1 $2\" in\n" +
		"  'issue create') printf '%s\\n' 'https://github.com/owner/repo/issues/8' ;;\n" +
		"  'issue edit') printf '%s\\n' 'https://github.com/owner/repo/issues/7' ;;\n" +
		"  'issue close') printf '%s\\n' 'https://github.com/owner/repo/issues/7' ;;\n" +
		"  'issue comment') printf '%s\\n' 'https://github.com/owner/repo/issues/7#issuecomment-5' ;;\n" +
		"  *) exit 3 ;;\nesac\n"
	if err := os.WriteFile(gh, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		number int
		args   []string
		shared []string
	}{
		{"create", 0, []string{"issue", "create", "--title", "New", "--body-file", bodyFile}, []string{"operation", "repository", "success", "url"}},
		{"edit", 7, []string{"issue", "edit", "7", "--body-file", bodyFile}, []string{"operation", "repository", "number", "success"}},
		{"close", 7, []string{"issue", "close", "7"}, []string{"operation", "repository", "number", "success"}},
		{"comment", 7, []string{"issue", "comment", "7", "--body-file", bodyFile}, []string{"operation", "repository", "number", "success"}},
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
			for _, key := range append([]string{"provider"}, tc.shared...) {
				if !reflect.DeepEqual(tsEnvelope[key], goEnvelope[key]) {
					t.Errorf("%s envelope %s differs: TypeScript=%v Go=%v", tc.name, key, tsEnvelope[key], goEnvelope[key])
				}
			}
			if tc.number > 0 && goEnvelope["number"] != float64(tc.number) {
				t.Errorf("Go %s number=%v, want %d", tc.name, goEnvelope["number"], tc.number)
			}
			if got := tsEnvelope["operation"]; got != "issue."+tc.name {
				t.Errorf("TypeScript operation=%v, want issue.%s", got, tc.name)
			}
		})
	}
}

package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestReleaseCreateValidatesNotesBeforeProviderSetup(t *testing.T) {
	t.Setenv("SC_ALLOW_DESTRUCTIVE", "1")
	t.Setenv("GITHUB_TOKEN", "")
	base := []string{"release", "create", "--provider", "invalid", "--repo", "owner/repo", "--tag", "v1", "--title", "Release", "--yes"}
	for _, tc := range []struct {
		name string
		file func(*testing.T) string
		want string
	}{
		{name: "unreadable", file: func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.md") }, want: "could not read release notes file"},
		{name: "empty", file: func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "empty.md")
			if err := os.WriteFile(path, []byte(" \n\t"), 0600); err != nil {
				t.Fatal(err)
			}
			return path
		}, want: "release notes file must not be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append(append([]string{}, base...), "--notes-file", tc.file(t))
			var stdout, stderr bytes.Buffer
			code := Execute(args, &stdout, &stderr)
			if code == 0 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "invalid provider") {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestReleaseCreateRejectsInvalidTagBeforeProviderSetup(t *testing.T) {
	args := []string{"release", "create", "--provider", "invalid", "--repo", "owner/repo", "--tag", "v1..2", "--title", "Release", "--notes-file", "missing.md", "--yes"}
	var stdout, stderr bytes.Buffer
	code := Execute(args, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "--tag must be a valid Git tag name") || strings.Contains(stderr.String(), "invalid provider") || strings.Contains(stderr.String(), "could not read release notes") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestReleaseCreateForBothProviders(t *testing.T) {
	for _, provider := range []string{"github", "forgejo"} {
		t.Run(provider, func(t *testing.T) {
			requestSeen := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if provider == "github" {
					if r.Method != http.MethodPost || r.URL.Path != "/api/v3/repos/acme/widget/releases" {
						http.NotFound(w, r)
						return
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode GitHub request: %v", err)
					}
					requestSeen = body["tag_name"] == "v1.2.3" && body["name"] == "Stable" && body["body"] == "Private release notes" && body["draft"] == true && body["prerelease"] == true
					_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","name":"Stable","body":"Private release notes","draft":true,"prerelease":true,"html_url":"https://github.test/acme/widget/releases/tag/v1.2.3"}`))
					return
				}
				if r.Method == http.MethodGet && r.URL.Path == "/api/v1/version" {
					_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/acme/widget/releases" {
					http.NotFound(w, r)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode Forgejo request: %v", err)
				}
				requestSeen = body["tag_name"] == "v1.2.3" && body["name"] == "Stable" && body["body"] == "Private release notes" && body["draft"] == true && body["prerelease"] == true
				_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","name":"Stable","body":"Private release notes","draft":true,"prerelease":true,"html_url":"https://forgejo.test/acme/widget/releases/tag/v1.2.3"}`))
			}))
			defer server.Close()
			t.Setenv("SC_ALLOW_DESTRUCTIVE", "1")
			t.Setenv("GITHUB_TOKEN", "")
			t.Setenv("GH_TOKEN", "")
			t.Setenv("FORGEJO_TOKEN", "")
			if provider == "github" {
				t.Setenv("GITHUB_TOKEN", "test-token")
			} else {
				t.Setenv("FORGEJO_TOKEN", "test-token")
			}
			notesFile := filepath.Join(t.TempDir(), "release-notes.md")
			if err := os.WriteFile(notesFile, []byte("Private release notes"), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"release", "create", "--provider", provider, "--host", server.URL, "--repo", "acme/widget", "--tag", "v1.2.3", "--title", "Stable", "--notes-file", notesFile, "--draft", "--prerelease", "--yes"}
			var stdout, stderr bytes.Buffer
			if code := Execute(args, &stdout, &stderr); code != 0 {
				t.Fatalf("Execute exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if !requestSeen || !strings.Contains(stdout.String(), `"operation":"release.create"`) || !strings.Contains(stdout.String(), `"success":true`) || !strings.Contains(stdout.String(), `"draft":true`) || !strings.Contains(stdout.String(), `"prerelease":true`) {
				t.Fatalf("request or normalized result missing: requestSeen=%v stdout=%q", requestSeen, stdout.String())
			}
			if strings.Contains(stdout.String(), "Private release notes") {
				t.Fatal("release output leaked notes")
			}
		})
	}
}

func TestReleaseCreateMissingOptInStopsBeforeProviderSetup(t *testing.T) {
	t.Setenv("SC_ALLOW_DESTRUCTIVE", "")
	args := []string{"release", "create", "--provider", "invalid", "--repo", "owner/repo", "--tag", "v1", "--title", "Release", "--notes-file", "does-not-exist", "--yes"}
	var stdout, stderr bytes.Buffer
	if code := Execute(args, &stdout, &stderr); code != core.ExitUnsupported || !strings.Contains(stderr.String(), "SC_ALLOW_DESTRUCTIVE=1") || strings.Contains(stderr.String(), "invalid provider") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

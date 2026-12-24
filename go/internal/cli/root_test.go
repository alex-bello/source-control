package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"git.dageniusal.top/operator/source-control/go/internal/providers"
	"github.com/spf13/cobra"
)

func TestHelpAndVersionDoNotLaunchNativeTools(t *testing.T) {
	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "native-tool-called")
	for _, name := range []string{"gh", "tea"} {
		path := filepath.Join(binDir, name)
		contents := "#!/bin/sh\nprintf called >> '" + marker + "'\n"
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"--help"}, want: "Standalone source-control CLI"},
		{args: []string{"--version"}, want: "sc-go version dev"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Execute(tc.args, &stdout, &stderr); code != 0 {
			t.Fatalf("Execute(%v) exit = %d; stderr=%s", tc.args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Fatalf("Execute(%v) output %q does not contain %q", tc.args, stdout.String(), tc.want)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("native tool was launched; marker stat error = %v", err)
	}
}

func TestWriteDiagnosticRedactsSensitiveEnvironmentValues(t *testing.T) {
	secret := "known-environment-token-value"
	t.Setenv("SOURCE_CONTROL_API_TOKEN", secret)
	redactor := core.NewRedactorFromEnvironment(os.Environ())
	var stderr bytes.Buffer

	writeDiagnostic(&stderr, core.NewError(core.ErrorNative, "provider failure: %s", secret), redactor)
	if strings.Contains(stderr.String(), secret) {
		t.Fatalf("diagnostic leaked sensitive environment value: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "[redacted]") {
		t.Fatalf("diagnostic did not mark the sensitive environment value: %q", stderr.String())
	}
}

func TestExitCodeMapsSharedErrors(t *testing.T) {
	for _, tc := range []struct {
		kind core.ErrorKind
		want int
	}{
		{core.ErrorUsage, 2}, {core.ErrorDetection, 3}, {core.ErrorUnsupported, 4},
		{core.ErrorMissing, 5}, {core.ErrorAuthentication, 6}, {core.ErrorNative, 7},
		{core.ErrorNormalize, 8}, {core.ErrorVersion, 9},
	} {
		if got := ExitCode(&core.Error{Kind: tc.kind}); got != tc.want {
			t.Errorf("ExitCode(%s) = %d, want %d", tc.kind, got, tc.want)
		}
	}
	if got := ExitCode(nil); got != 0 {
		t.Fatalf("ExitCode(nil) = %d, want 0", got)
	}
}

func TestParseGitRemoteGitHubForms(t *testing.T) {
	for _, remote := range []string{"https://github.com/acme/widget.git", "git@github.com:acme/widget.git", "ssh://git@github.com/acme/widget.git"} {
		host, repo, ok := parseGitRemote(remote)
		if !ok || host != "github.com" || strings.Trim(repo, "/") != "acme/widget.git" {
			t.Errorf("parseGitRemote(%q) = %q, %q, %v", remote, host, repo, ok)
		}
	}
}

func TestForgejoVersionProbe(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		redirect bool
		want     bool
	}{
		{name: "valid", status: http.StatusOK, body: `{"version":"8.0.0"}`, want: true},
		{name: "empty version", status: http.StatusOK, body: `{"version":""}`},
		{name: "malformed", status: http.StatusOK, body: `{`},
		{name: "unavailable", status: http.StatusServiceUnavailable, body: `{"version":"8.0.0"}`},
		{name: "cross-host redirect", status: http.StatusFound, redirect: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/version" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected probe request: %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				if tc.redirect {
					http.Redirect(w, r, "https://example.invalid/api/v1/version", http.StatusFound)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer s.Close()
			if got := isForgejoHost(context.Background(), s.URL); got != tc.want {
				t.Fatalf("isForgejoHost() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExplicitProviderBypassesRemoteDetection(t *testing.T) {
	cmd := &cobra.Command{}
	id, repo, err := detectProviderIdentity(cmd, "forgejo", "owner/repo", "")
	if err != nil || id != core.ProviderForgejo || repo != "owner/repo" {
		t.Fatalf("explicit provider = %q %q %v", id, repo, err)
	}
}

func TestUnexpectedArgumentsReturnUsageDiagnostic(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("Execute exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unexpected arguments") {
		t.Fatalf("missing usage diagnostic: %q", stderr.String())
	}
}

func TestIssueCommandsAreRegisteredAndRedactionGuardRunsBeforeProviderAccess(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"issue", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("issue help exit = %d; stderr=%s", code, stderr.String())
	}
	for _, name := range []string{"list", "view", "comments", "create", "edit", "remove-label", "close", "comment"} {
		if !strings.Contains(stdout.String(), name) {
			t.Errorf("issue help missing %q", name)
		}
	}
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("keep [redacted]"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code := Execute([]string{"issue", "comment", "1", "--repo", "owner/repo", "--provider", "github", "--body-file", body}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "redaction marker") {
		t.Fatalf("redaction guard exit=%d stderr=%q", code, stderr.String())
	}
}

func TestLabelListRejectsInvalidScopeBeforeProviderAccess(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"label", "list", "--provider", "github", "--host", "https://127.0.0.1:1", "--repo", "owner/repo", "--scope", "invalid"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--scope must be repo, org, or all") {
		t.Fatalf("invalid scope exit=%d stderr=%q", code, stderr.String())
	}
}

func TestIssueEditPreflightsAmbiguousLabelBeforeBodyWrite(t *testing.T) {
	var writes int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/labels") {
			writes++
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`[{"id":1,"node_id":"LA_one","name":"bug"},{"id":2,"node_id":"LA_two","name":"bug"}]`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "fixture-token")
	bodyFile := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(bodyFile, []byte("replacement body"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"issue", "edit", "7", "--body-file", bodyFile, "--add-label", "bug", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}, &stdout, &stderr)
	if code != 8 || !strings.Contains(stderr.String(), "ambiguous") {
		t.Fatalf("ambiguous label exit=%d stderr=%q", code, stderr.String())
	}
	if writes != 0 {
		t.Fatalf("preflight made %d issue writes", writes)
	}
}

func TestNewRootCommandCarriesInvocationRedactor(t *testing.T) {
	redactor := core.NewRedactor()
	cmd := NewRootCommand(redactor)
	if got := invocationRedactor(cmd.Context()); got != redactor {
		t.Fatalf("invocationRedactor() = %p, want %p", got, redactor)
	}
}

func TestPullRequestCommandsAreRegistered(t *testing.T) {
	cmd := NewRootCommand(core.NewRedactor())
	for _, name := range []string{"list", "view", "comments", "edit", "diff", "checks", "create", "comment", "ready", "checkout"} {
		found, _, err := cmd.Find([]string{"pr", name})
		if err != nil || found == nil || found.Name() != name {
			t.Fatalf("pr %s not registered: command=%v err=%v", name, found, err)
		}
	}
}

func TestPullRequestNumberValidationPrecedesAuthentication(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"pr", "view", "0", "--provider", "github", "--repo", "owner/repo"}, &stdout, &stderr)
	if code != core.ExitUsage {
		t.Fatalf("exit=%d, want usage %d; stderr=%s", code, core.ExitUsage, stderr.String())
	}
	if !strings.Contains(stderr.String(), "must be positive") {
		t.Fatalf("unexpected diagnostic: %q", stderr.String())
	}
}

func TestCapabilitiesCommandReportsProviderSupport(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"capabilities", "--provider", "github"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Execute exit = %d; stderr=%s", code, stderr.String())
	}
	for _, want := range []string{`"provider":"github"`, `"repository":true`, `"auth":true`, `"labels":true`, `"issues":true`, `"pulls":true`, `"pr_merge":true`, `"pr_close":true`, `"release_create":true`} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("capabilities output %q missing %q", stdout.String(), want)
		}
	}
}

func TestPullRequestDestructiveCommandsGateBeforeProviderSetup(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "merge", args: []string{"pr", "merge", "1", "--method", "squash", "--yes", "--provider", "invalid", "--repo", "owner/repo"}},
		{name: "close", args: []string{"pr", "close", "1", "--yes", "--provider", "invalid", "--repo", "owner/repo"}},
		{name: "release create", args: []string{"release", "create", "--tag", "v1", "--title", "Release", "--notes-file", "notes.md", "--yes", "--provider", "invalid", "--repo", "owner/repo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name+" requires environment opt-in", func(t *testing.T) {
			t.Setenv("SC_ALLOW_DESTRUCTIVE", "")
			var stdout, stderr bytes.Buffer
			code := Execute(tt.args, &stdout, &stderr)
			if code != core.ExitUnsupported || !strings.Contains(stderr.String(), "SC_ALLOW_DESTRUCTIVE=1") {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
	t.Run("merge requires per-call confirmation", func(t *testing.T) {
		t.Setenv("SC_ALLOW_DESTRUCTIVE", "1")
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"pr", "merge", "1", "--provider", "invalid", "--repo", "owner/repo"}, &stdout, &stderr)
		if code != core.ExitUnsupported || !strings.Contains(stderr.String(), "--yes") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
	})
	t.Run("invalid merge method is rejected before provider setup", func(t *testing.T) {
		t.Setenv("SC_ALLOW_DESTRUCTIVE", "1")
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"pr", "merge", "1", "--method", "fast-forward", "--yes", "--provider", "invalid", "--repo", "owner/repo"}, &stdout, &stderr)
		if code != core.ExitUsage || !strings.Contains(stderr.String(), "merge, squash, or rebase") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
	})
	t.Run("release create requires per-call confirmation", func(t *testing.T) {
		t.Setenv("SC_ALLOW_DESTRUCTIVE", "1")
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"release", "create", "--tag", "v1", "--title", "Release", "--notes-file", "notes.md", "--provider", "invalid", "--repo", "owner/repo"}, &stdout, &stderr)
		if code != core.ExitUnsupported || !strings.Contains(stderr.String(), "--yes") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
	})
}

func TestCredentialUsesEnvironmentBeforeHostScopedKeyring(t *testing.T) {
	store := &fakeCredentialStore{values: map[string]string{}}
	ctx := t.Context()
	key := providers.CredentialKey(core.ProviderGitHub, "https://github.com")
	store.values[key] = "stored-token"
	t.Setenv("GITHUB_TOKEN", "environment-token")
	t.Setenv("GH_TOKEN", "")
	token, source, err := credential(ctx, core.ProviderGitHub, "https://github.com", store)
	if err != nil || token != "environment-token" || source != "environment" {
		t.Fatalf("credential = %q, %q, %v", token, source, err)
	}
	t.Setenv("GITHUB_TOKEN", "")
	token, source, err = credential(ctx, core.ProviderGitHub, "https://github.com", store)
	if err != nil || token != "stored-token" || source != "keyring" {
		t.Fatalf("credential = %q, %q, %v", token, source, err)
	}
	token, _, err = credential(ctx, core.ProviderGitHub, "https://enterprise.example", store)
	if err != nil || token != "" {
		t.Fatalf("host-scoped credential = %q, %v", token, err)
	}
}

func TestAuthLoginStatusLogoutUsesHostScopedKeyring(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-login-token" {
			t.Errorf("authorization header missing")
		}
		if r.URL.Path != "/api/v3/user" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"login":"alice"}`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	var stdout, stderr bytes.Buffer
	store := &fakeCredentialStore{values: map[string]string{}}
	cmd := NewRootCommandWithStore(core.NewRedactor(), store)
	cmd.SetArgs([]string{"auth", "login", "--provider", "github", "--host", server.URL})
	cmd.SetIn(strings.NewReader("secret-login-token\n"))
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("login: %v; stderr=%s", err, stderr.String())
	}
	if strings.Contains(stdout.String(), "secret-login-token") || !strings.Contains(stdout.String(), `"account":"alice"`) {
		t.Fatalf("login output leaked token or missed account: %q", stdout.String())
	}
	key := providers.CredentialKey(core.ProviderGitHub, server.URL)
	if token := store.values[key]; token != "secret-login-token" {
		t.Fatalf("stored credential = %q", token)
	}
	stdout.Reset()
	stderr.Reset()
	cmd = NewRootCommandWithStore(core.NewRedactor(), store)
	cmd.SetArgs([]string{"auth", "status", "--provider", "github", "--host", server.URL})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("status: %v; stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"authenticated":true`) || !strings.Contains(stdout.String(), `"credential_source":"keyring"`) {
		t.Fatalf("status output missing auth state/source: %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	cmd = NewRootCommandWithStore(core.NewRedactor(), store)
	cmd.SetArgs([]string{"auth", "logout", "--provider", "github", "--host", server.URL})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("logout: %v; stderr=%s", err, stderr.String())
	}
	if token := store.values[key]; token != "" {
		t.Fatalf("credential after logout = %q", token)
	}
}

func TestAuthLogoutReportsEnvironmentCredentialStillActive(t *testing.T) {
	for _, token := range []string{"github_pat_valid_looking_sentinel", "invalid-unvalidated-environment-sentinel"} {
		t.Run(token, func(t *testing.T) {
			store := &fakeCredentialStore{values: map[string]string{}}
			t.Setenv("GITHUB_TOKEN", token)
			t.Setenv("GH_TOKEN", "")
			var stdout, stderr bytes.Buffer
			cmd := NewRootCommandWithStore(core.NewRedactor(), store)
			cmd.SetArgs([]string{"auth", "logout", "--provider", "github"})
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("logout: %v; stderr=%s", err, stderr.String())
			}
			for _, want := range []string{`"environment_credential_remains":true`, `"credential_source":"environment"`, `"authentication_validity":"unknown"`} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("logout output %q missing %q", stdout.String(), want)
				}
			}
			if strings.Contains(stdout.String(), `"authenticated":true`) || strings.Contains(stdout.String(), token) {
				t.Fatalf("logout output claimed authentication or exposed token: %q", stdout.String())
			}
		})
	}
}

func TestAuthLogoutReportsUnauthenticatedWhenNoEnvironmentCredentialRemains(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	var stdout, stderr bytes.Buffer
	cmd := NewRootCommandWithStore(core.NewRedactor(), &fakeCredentialStore{values: map[string]string{}})
	cmd.SetArgs([]string{"auth", "logout", "--provider", "github"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("logout: %v; stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"authenticated":false`) || !strings.Contains(stdout.String(), `"environment_credential_remains":false`) {
		t.Fatalf("logout output = %q", stdout.String())
	}
}

func TestCredentialStoreUnavailableFailsClosed(t *testing.T) {
	store := &fakeCredentialStore{err: context.DeadlineExceeded}
	var stdout, stderr bytes.Buffer
	cmd := NewRootCommandWithStore(core.NewRedactor(), store)
	cmd.SetArgs([]string{"auth", "status", "--provider", "github"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err == nil {
		t.Fatal("status succeeded with unavailable credential store")
	} else if !strings.Contains(err.Error(), "secure credential storage is unavailable") {
		t.Fatalf("unexpected error: %v", err)
	}
}

type fakeCredentialStore struct {
	values map[string]string
	err    error
}

func (s *fakeCredentialStore) Get(_ context.Context, key string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.values[key], nil
}
func (s *fakeCredentialStore) Set(_ context.Context, key, value string) error {
	if s.err != nil {
		return s.err
	}
	s.values[key] = value
	return nil
}
func (s *fakeCredentialStore) Delete(_ context.Context, key string) error {
	if s.err != nil {
		return s.err
	}
	delete(s.values, key)
	return nil
}

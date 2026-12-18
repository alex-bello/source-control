package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

// This end-to-end differential case compares a normalized PR list from the
// TypeScript CLI (native gh stub) with Go's direct GitHub API adapter.
func TestDifferentialGitHubPullListEnvelope(t *testing.T) {
	const native = `[{"number":8,"title":"Feature","body":"Body","state":"OPEN","author":{"login":"octo"},"url":"https://github.com/owner/repo/pull/8","labels":[{"name":"bug"}],"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","baseRefName":"main","headRefName":"feature","isDraft":true,"mergeable":"MERGEABLE"}]`
	const api = `[{"number":8,"title":"Feature","body":"Body","state":"open","user":{"login":"octo"},"html_url":"https://github.com/owner/repo/pull/8","labels":[{"name":"bug"}],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z","base":{"ref":"main"},"head":{"ref":"feature"},"draft":true,"mergeable":true}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/repos/owner/repo/pulls" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(api))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")

	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "list"}
	ts := runTypeScriptPullStub(t, args, native)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "list", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR list exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository"} {
		if !jsonEqual(got[key], want[key]) {
			t.Errorf("normalized field %q differs: Go=%#v TypeScript=%#v", key, got[key], want[key])
		}
	}
	gotItems := got["items"].([]any)
	wantItems := want["items"].([]any)
	if len(gotItems) != 1 || len(wantItems) != 1 {
		t.Fatalf("unexpected PR list lengths: Go=%d TypeScript=%d", len(gotItems), len(wantItems))
	}
	gotItem := gotItems[0].(map[string]any)
	wantItem := wantItems[0].(map[string]any)
	for _, key := range []string{"number", "title", "body", "state", "author", "url", "labels", "createdAt", "updatedAt", "base", "head", "draft", "mergeable"} {
		if !jsonEqual(gotItem[key], wantItem[key]) {
			t.Errorf("normalized PR field %q differs: Go=%#v TypeScript=%#v", key, gotItem[key], wantItem[key])
		}
	}
}

func TestDifferentialGitHubPullViewEnvelope(t *testing.T) {
	const native = `{"number":8,"title":"Feature","body":"Body","state":"OPEN","author":{"login":"octo"},"url":"https://github.com/owner/repo/pull/8","labels":[{"name":"bug"}],"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","baseRefName":"main","headRefName":"feature","isDraft":true,"mergeable":"MERGEABLE"}`
	const api = `{"number":8,"title":"Feature","body":"Body","state":"open","user":{"login":"octo"},"html_url":"https://github.com/owner/repo/pull/8","labels":[{"name":"bug"}],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z","base":{"ref":"main"},"head":{"ref":"feature","sha":"deadbeef"},"draft":true,"mergeable":true}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/repos/owner/repo/pulls/8" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(api))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "view", "8"}
	ts := runTypeScriptPullStub(t, args, native)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "view", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR view exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository"} {
		if !jsonEqual(got[key], want[key]) {
			t.Errorf("normalized field %q differs: Go=%#v TypeScript=%#v", key, got[key], want[key])
		}
	}
	gotItem := got["item"].(map[string]any)
	wantItem := want["item"].(map[string]any)
	for _, key := range []string{"number", "title", "body", "state", "author", "url", "labels", "createdAt", "updatedAt", "base", "head", "draft", "mergeable"} {
		if !jsonEqual(gotItem[key], wantItem[key]) {
			t.Errorf("normalized PR field %q differs: Go=%#v TypeScript=%#v", key, gotItem[key], wantItem[key])
		}
	}
}

func TestDifferentialGitHubPullDiffEnvelope(t *testing.T) {
	const diff = "diff --git a/a.txt b/a.txt\n+change\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/repos/owner/repo/pulls/8" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.github.diff")
		_, _ = w.Write([]byte(diff))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "diff", "8"}
	ts := runTypeScriptPullStub(t, args, diff)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "diff", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR diff exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository", "number", "diff"} {
		if !jsonEqual(got[key], want[key]) {
			t.Errorf("normalized field %q differs: Go=%#v TypeScript=%#v", key, got[key], want[key])
		}
	}
}

func TestDifferentialGitHubPullChecksEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/repos/owner/repo/pulls/8":
			_, _ = w.Write([]byte(`{"number":8,"head":{"sha":"deadbeef"}}`))
		case "/api/v3/repos/owner/repo/commits/deadbeef/check-runs":
			_, _ = w.Write([]byte(`{"total_count":1,"check_runs":[{"name":"build","status":"completed","conclusion":"success","html_url":"https://ci.example/run/1","app":{"name":"ci"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	native := `[{"name":"build","state":"success","bucket":"pass","link":"https://ci.example/run/1","workflow":"ci"}]`
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "checks", "8"}
	ts := runTypeScriptPullStub(t, args, native)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "checks", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR checks exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized checks differ: Go=%#v TypeScript=%#v", got, want)
	}
}

func TestDifferentialGitHubPullCommentsEnvelope(t *testing.T) {
	const comment = `{"id":17,"user":{"login":"octo"},"body":"Looks good","html_url":"https://github.com/owner/repo/pull/8#issuecomment-17","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/repos/owner/repo/issues/8/comments" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("[" + comment + "]"))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	native := `{"number":8,"comments":[{"id":17,"author":{"login":"octo"},"body":"Looks good","url":"https://github.com/owner/repo/pull/8#issuecomment-17","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"}]}`
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "comments", "8"}
	ts := runTypeScriptPullStub(t, args, native)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "comments", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR comments exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized comments differ: Go=%#v TypeScript=%#v", got, want)
	}
}

func TestDifferentialGitHubPullCommentWriteEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v3/repos/owner/repo/issues/8/comments" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"id":17,"body":"Looks good","html_url":"https://github.com/owner/repo/pull/8"}`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	body := filepath.Join(t.TempDir(), "comment.md")
	if err := os.WriteFile(body, []byte("Looks good"), 0o600); err != nil {
		t.Fatal(err)
	}
	response := "https://github.com/owner/repo/pull/8"
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "comment", "8", "--body-file", body}
	ts := runTypeScriptPullStub(t, args, response)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "comment", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--body-file", body}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR comment exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized comment write differs: Go=%#v TypeScript=%#v", got, want)
	}
}

func TestDifferentialGitHubPullCreateEnvelope(t *testing.T) {
	const url = "https://github.com/owner/repo/pull/9"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v3/repos/owner/repo/pulls" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"number":9,"title":"Feature","body":"Description","state":"open","html_url":"` + url + `","base":{"ref":"main"},"head":{"ref":"feature"}}`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("Description"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "create", "--base", "main", "--head", "feature", "--title", "Feature", "--body-file", body}
	ts := runTypeScriptPullStub(t, args, url)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "create", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--base", "main", "--head", "feature", "--title", "Feature", "--body-file", body}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR create exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository", "success", "number", "title", "base", "head", "state"} {
		if !jsonEqual(got[key], want[key]) {
			t.Errorf("normalized PR create field %q differs: Go=%#v TypeScript=%#v", key, got[key], want[key])
		}
	}
	if got["url"] != url || want["url"] != "https://github.com/owner/repo/pulls/9" {
		t.Errorf("canonical PR URL forms differ unexpectedly: Go=%#v TypeScript=%#v", got["url"], want["url"])
	}
}

func TestDifferentialGitHubPullEditEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v3/repos/owner/repo/pulls/8" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"number":8,"html_url":"https://github.com/owner/repo/pull/8"}`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("Updated body"), 0o600); err != nil {
		t.Fatal(err)
	}
	url := "https://github.com/owner/repo/pull/8"
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "edit", "8", "--body-file", body}
	ts := runTypeScriptPullStub(t, args, url)
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "edit", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--body-file", body}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR edit exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized PR edit differs: Go=%#v TypeScript=%#v", got, want)
	}
}

func TestDifferentialGitHubPullReadyEnvelope(t *testing.T) {
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/owner/repo/pulls/8":
			reads++
			draft := reads == 1
			_, _ = w.Write([]byte(`{"number":8,"node_id":"PR_123","html_url":"https://github.com/owner/repo/pulls/8","draft":` + map[bool]string{true: "true", false: "false"}[draft] + `}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/graphql":
			_, _ = w.Write([]byte(`{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":false}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	args := []string{"--provider", "github", "--repo", "owner/repo", "pr", "ready", "8"}
	ts := runTypeScriptPullStub(t, args, "")
	var stdout, stderr bytes.Buffer
	goArgs := []string{"pr", "ready", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(goArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR ready exit=%d stderr=%q", code, stderr.String())
	}
	var want, got map[string]any
	if err := json.Unmarshal([]byte(ts), &want); err != nil {
		t.Fatalf("decode TypeScript output: %v", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized PR ready differs: Go=%#v TypeScript=%#v", got, want)
	}
	if reads != 3 {
		t.Fatalf("PR was read %d times, want initial read, provider verification, and envelope read", reads)
	}
}

func TestDifferentialGitHubPullCheckoutEnvelope(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	work := filepath.Join(root, "work")
	gitTestCommand(t, root, "init", "--bare", "--initial-branch=main", bare)
	gitTestCommand(t, root, "init", "--initial-branch=main", work)
	gitTestCommand(t, work, "config", "user.name", "Differential Test")
	gitTestCommand(t, work, "config", "user.email", "differential@example.test")
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTestCommand(t, work, "add", "README.md")
	gitTestCommand(t, work, "commit", "-m", "fixture")
	gitTestCommand(t, work, "push", "file://"+bare, "HEAD:refs/heads/main")
	commit := strings.TrimSpace(gitTestCommand(t, work, "rev-parse", "HEAD"))
	gitTestCommand(t, bare, "update-ref", "refs/pull/8/head", commit)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/repos/owner/repo/pulls/8" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"number":8,"title":"Feature","html_url":"https://github.com/owner/repo/pull/8"}`))
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	remoteURL := strings.TrimRight(server.URL, "/") + "/owner/repo.git"
	gitTestCommand(t, work, "remote", "add", "origin", remoteURL)
	if !checkoutRemoteMatchesRepository(remoteURL, core.ProviderGitHub, server.URL, "owner", "repo") {
		t.Fatalf("test remote %q does not match host %q", remoteURL, server.URL)
	}
	if actual := strings.TrimSpace(gitTestCommand(t, work, "remote", "get-url", "origin")); actual != remoteURL {
		t.Fatalf("origin URL is %q, want %q", actual, remoteURL)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gitShimDir := filepath.Join(root, "git-shim")
	if err := os.Mkdir(gitShimDir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitShim := filepath.Join(gitShimDir, "git")
	config := "url.file://" + bare + ".insteadOf=" + remoteURL
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = fetch ]; then shift; exec %q -c %q fetch \"$@\"; fi\nexec %q \"$@\"\n", realGit, config, realGit)
	if err := os.WriteFile(gitShim, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gitShimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(work)

	var stdout, stderr bytes.Buffer
	args := []string{"pr", "checkout", "8", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(args, &stdout, &stderr); code != 0 {
		t.Fatalf("Go PR checkout exit=%d stderr=%q", code, stderr.String())
	}
	var got, want map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode Go output: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"provider":"github","operation":"pr.checkout","repository":"owner/repo","number":8,"success":true}`), &want); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("normalized PR checkout differs: Go=%#v expected=%#v", got, want)
	}
	if branch := strings.TrimSpace(gitTestCommand(t, work, "branch", "--show-current")); branch != "pr-8" {
		t.Fatalf("checkout selected branch %q, want pr-8", branch)
	}
}

func gitTestCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, output)
	}
	return string(output)
}

func runTypeScriptPullStub(t *testing.T, args []string, response string) string {
	t.Helper()
	root := repoRoot(t)
	dir := t.TempDir()
	stub := filepath.Join(dir, "gh")
	script := "#!/bin/sh\nprintf '%s' \"$SC_TEST_RESPONSE\"\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	gitStub := filepath.Join(dir, "git")
	if err := os.WriteFile(gitStub, []byte("#!/bin/sh\nprintf '%s\\n' 'git@github.com:owner/repo.git'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	commandArgs := append([]string{filepath.Join(root, "scripts", "sc")}, args...)
	cmd := exec.Command("node", commandArgs...)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "SC_SKIP_VERSION_CHECK=1", "SC_TEST_RESPONSE="+response)
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("TypeScript CLI %v: %v", args, err)
	}
	return string(output)
}

func jsonEqual(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

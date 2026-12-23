package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/spf13/cobra"
)

func TestPullRequestHelpListsCommandsAndFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"pr", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exit %d: %s", code, stderr.String())
	}
	for _, want := range []string{"list", "view", "comments", "edit", "diff", "checks", "create", "comment", "ready", "checkout", "--provider", "--repo"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("PR help missing %q: %s", want, stdout.String())
		}
	}
}

func TestPullRequestBodyFilesRequireExplicitRedactionOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(path, []byte("token: [redacted]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBodyFile(path, false); err == nil || !strings.Contains(err.Error(), "--allow-redacted") {
		t.Fatalf("expected redaction guard, got %v", err)
	}
	if body, err := readBodyFile(path, true); err != nil || body != "token: [redacted]\n" {
		t.Fatalf("override body = %q, %v", body, err)
	}
}

func TestPullRequestNumberRejectsInvalidValues(t *testing.T) {
	for _, arg := range []string{"0", "-1", "abc"} {
		var stdout, stderr bytes.Buffer
		if code := Execute([]string{"pr", "view", arg, "--provider", "github", "--repo", "acme/widget"}, &stdout, &stderr); code != 2 {
			t.Fatalf("view %q exit=%d, stderr=%s", arg, code, stderr.String())
		}
	}
}

func TestPRMutationEnvelopeMatchesProviderContract(t *testing.T) {
	got := prMutationEnvelope(core.ProviderForgejo, "pr.comment", "owner/repo", 12, "https://forgejo.test/pulls/12#issuecomment-4")
	if got["provider"] != core.ProviderForgejo || got["operation"] != "pr.comment" || got["repository"] != "owner/repo" || got["number"] != 12 || got["success"] != true || got["url"] != "https://forgejo.test/pulls/12#issuecomment-4" {
		t.Fatalf("unexpected mutation envelope: %#v", got)
	}
	if _, hasItem := got["item"]; hasItem {
		t.Fatalf("mutation envelope must not contain nested item: %#v", got)
	}
}

func TestPullRequestCheckoutRefusesExistingBranch(t *testing.T) {
	repo, owner, name := createPullRemote(t)
	runGit(t, repo, "branch", "pr-7")
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := checkoutPullRequest(cmd, fakePulls{}, core.ProviderForgejo, "https://forgejo.test", owner, name, 7); err == nil {
		t.Fatal("checkout overwrote existing branch")
	}
	if got := runGit(t, repo, "branch", "--show-current"); got != "main" {
		t.Fatalf("current branch=%q", got)
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected success output: %s", out.String())
	}
}

func TestPullRequestCheckoutRejectsMismatchedOrigin(t *testing.T) {
	repo, owner, name := createPullRemote(t)
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	var out bytes.Buffer
	cmd.SetOut(&out)
	err := checkoutPullRequest(cmd, fakePulls{}, core.ProviderForgejo, "https://forgejo.test", owner, name, 7)
	if err == nil || !strings.Contains(err.Error(), "origin remote does not match") {
		t.Fatalf("expected mismatched origin error, got %v", err)
	}
	if got := runGit(t, repo, "branch", "--list", "pr-7"); got != "" {
		t.Fatalf("unexpected local branch after rejected checkout: %q", got)
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected success output: %s", out.String())
	}
}

func TestCheckoutRemoteMatchesSelectedRepository(t *testing.T) {
	cases := []struct {
		name, remote string
		id           core.ProviderID
		host         string
		owner, repo  string
		want         bool
	}{
		{name: "GitHub SSH default host", remote: "git@github.com:acme/widget.git", id: core.ProviderGitHub, host: "https://api.github.com", owner: "acme", repo: "widget", want: true},
		{name: "Forgejo HTTPS", remote: "https://forgejo.test/acme/widget.git", id: core.ProviderForgejo, host: "https://forgejo.test", owner: "acme", repo: "widget", want: true},
		{name: "wrong repository", remote: "https://forgejo.test/acme/other.git", id: core.ProviderForgejo, host: "https://forgejo.test", owner: "acme", repo: "widget", want: false},
		{name: "wrong host", remote: "git@other.test:acme/widget.git", id: core.ProviderForgejo, host: "https://forgejo.test", owner: "acme", repo: "widget", want: false},
		{name: "local path", remote: "/tmp/remote.git", id: core.ProviderForgejo, host: "https://forgejo.test", owner: "acme", repo: "widget", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkoutRemoteMatchesRepository(tc.remote, tc.id, tc.host, tc.owner, tc.repo); got != tc.want {
				t.Fatalf("checkoutRemoteMatchesRepository() = %t, want %t", got, tc.want)
			}
		})
	}
}

func createPullRemote(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	local := filepath.Join(root, "local")
	runGit(t, root, "init", "--bare", "--initial-branch=main", remote)
	runGit(t, root, "--git-dir", remote, "config", "uploadpack.allowAnySHA1InWant", "true")
	runGit(t, root, "init", "--initial-branch=main", local)
	runGit(t, local, "config", "user.email", "test@example.invalid")
	runGit(t, local, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, local, "add", "README.md")
	runGit(t, local, "commit", "-m", "initial")
	runGit(t, local, "remote", "add", "origin", remote)
	runGit(t, local, "push", "origin", "HEAD:refs/pull/7/head")
	return local, "acme", "widget"
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

type fakePulls struct{}

func (fakePulls) ListPullRequests(context.Context, string, string, string, int) ([]core.PullRequest, error) {
	return nil, nil
}
func (fakePulls) GetPullRequest(context.Context, string, string, int) (core.PullRequest, error) {
	return core.PullRequest{Number: 7}, nil
}
func (fakePulls) EditPullRequest(context.Context, string, string, int, core.PullRequestEdit) (core.PullRequest, error) {
	return core.PullRequest{}, nil
}
func (fakePulls) CreatePullRequest(context.Context, string, string, core.PullRequestInput) (core.PullRequest, error) {
	return core.PullRequest{}, nil
}
func (fakePulls) ListPullRequestComments(context.Context, string, string, int) ([]core.PullRequestComment, error) {
	return nil, nil
}
func (fakePulls) CreatePullRequestComment(context.Context, string, string, int, string) (core.PullRequestComment, error) {
	return core.PullRequestComment{}, nil
}
func (fakePulls) GetPullRequestDiff(context.Context, string, string, int) (string, error) {
	return "", nil
}
func (fakePulls) ListPullRequestChecks(context.Context, string, string, int) ([]core.PullRequestCheck, error) {
	return nil, nil
}
func (fakePulls) MarkPullRequestReady(context.Context, string, string, int) error { return nil }

var _ core.PullRequestsV1 = fakePulls{}

package cli

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/spf13/cobra"
)

func addPullRequestCommands(root *cobra.Command, redactor *core.Redactor, store core.CredentialStore) {
	pr := &cobra.Command{Use: "pr", Short: "Pull request operations"}
	var provider, host, repo string
	pr.PersistentFlags().StringVar(&provider, "provider", "", "github or forgejo")
	pr.PersistentFlags().StringVar(&host, "host", "", "provider host")
	pr.PersistentFlags().StringVar(&repo, "repo", "", "OWNER/NAME")

	listState := "open"
	listLimit := 30
	list := &cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if listLimit < 1 || listLimit > 100 {
			return core.NewError(core.ErrorUsage, "--limit must be between 1 and 100")
		}
		return withPullProvider(cmd, provider, host, repo, store, redactor, func(p core.PullRequestsV1, id core.ProviderID, owner, name string) error {
			rows, err := p.ListPullRequests(cmd.Context(), owner, name, listState, listLimit)
			if err != nil {
				return core.NewError(core.ErrorNative, "pull request list failed")
			}
			items := make([]pullRequestOutput, 0, len(rows))
			for _, row := range rows {
				items = append(items, newPullRequestOutput(row))
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.list", "repository": repo, "items": items})
		})
	}}
	list.Flags().StringVar(&listState, "state", "open", "open, closed, or all")
	list.Flags().IntVar(&listLimit, "limit", 30, "maximum results (1-100)")
	pr.AddCommand(list)

	view := prNumberCommand("view", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		row, err := p.GetPullRequest(cmd.Context(), owner, name, n)
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request view failed")
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.view", "repository": repo, "item": newPullRequestOutput(row)})
	})
	pr.AddCommand(view)

	comments := prNumberCommand("comments", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		rows, err := p.ListPullRequestComments(cmd.Context(), owner, name, n)
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request comments failed")
		}
		items := make([]pullRequestCommentOutput, 0, len(rows))
		for _, row := range rows {
			items = append(items, newPullRequestCommentOutput(row))
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.comments", "repository": repo, "number": n, "items": items})
	})
	pr.AddCommand(comments)

	diff := prNumberCommand("diff", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		data, err := p.GetPullRequestDiff(cmd.Context(), owner, name, n)
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request diff failed")
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.diff", "repository": repo, "number": n, "diff": data})
	})
	pr.AddCommand(diff)

	checks := prNumberCommand("checks", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		rows, err := p.ListPullRequestChecks(cmd.Context(), owner, name, n)
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request checks failed")
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.checks", "repository": repo, "number": n, "items": normalizePullRequestChecks(rows)})
	})
	pr.AddCommand(checks)

	var editTitle, bodyFile string
	var editAllowRedacted bool
	edit := prNumberCommand("edit", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		body, err := readBodyFile(bodyFile, editAllowRedacted)
		if err != nil {
			return err
		}
		row, err := p.EditPullRequest(cmd.Context(), owner, name, n, core.PullRequestEdit{Title: editTitle, Body: &body})
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request edit failed")
		}
		return writeJSON(cmd.OutOrStdout(), prMutationEnvelope(id, "pr.edit", repo, n, row.URL))
	})
	edit.Flags().StringVar(&editTitle, "title", "", "pull request title")
	edit.Flags().StringVar(&bodyFile, "body-file", "", "path to pull request body")
	edit.Flags().BoolVar(&editAllowRedacted, "allow-redacted", false, "allow intentional redaction markers")
	_ = edit.MarkFlagRequired("body-file")
	pr.AddCommand(edit)

	var title, base, head, createBody string
	var labels []string
	var draft bool
	create := &cobra.Command{Use: "create", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return withPullProvider(cmd, provider, host, repo, store, redactor, func(p core.PullRequestsV1, id core.ProviderID, owner, name string) error {
			// PR creation is intentionally exempt from the writeback redaction guard.
			body, err := readBodyFile(createBody, true)
			if err != nil {
				return err
			}
			row, err := p.CreatePullRequest(cmd.Context(), owner, name, core.PullRequestInput{Title: title, Body: body, Head: head, Base: base, Draft: draft, Labels: labels})
			if err != nil {
				return core.NewError(core.ErrorNative, "pull request creation failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.create", "repository": repo, "success": true, "number": row.Number, "url": row.URL, "title": title, "base": base, "head": head, "state": "open"})
		})
	}}
	create.Flags().StringVar(&base, "base", "", "base branch")
	create.Flags().StringVar(&head, "head", "", "head branch")
	create.Flags().StringVar(&title, "title", "", "pull request title")
	create.Flags().StringVar(&createBody, "body-file", "", "path to pull request body")
	create.Flags().BoolVar(&draft, "draft", false, "create as draft")
	create.Flags().StringArrayVar(&labels, "label", nil, "label name (repeatable)")
	for _, f := range []string{"base", "head", "title", "body-file"} {
		_ = create.MarkFlagRequired(f)
	}
	pr.AddCommand(create)

	var commentBody string
	var commentAllowRedacted bool
	comment := prNumberCommand("comment", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		body, err := readBodyFile(commentBody, commentAllowRedacted)
		if err != nil {
			return err
		}
		row, err := p.CreatePullRequestComment(cmd.Context(), owner, name, n, body)
		if err != nil {
			return core.NewError(core.ErrorNative, "pull request comment failed")
		}
		return writeJSON(cmd.OutOrStdout(), prMutationEnvelope(id, "pr.comment", repo, n, row.URL))
	})
	comment.Flags().StringVar(&commentBody, "body-file", "", "path to comment body")
	comment.Flags().BoolVar(&commentAllowRedacted, "allow-redacted", false, "allow intentional redaction markers")
	_ = comment.MarkFlagRequired("body-file")
	pr.AddCommand(comment)

	ready := prNumberCommand("ready", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		if err := p.MarkPullRequestReady(cmd.Context(), owner, name, n); err != nil {
			return core.NewError(core.ErrorNative, "pull request ready promotion failed")
		}
		row, err := p.GetPullRequest(cmd.Context(), owner, name, n)
		if err != nil || row.Draft == nil || *row.Draft {
			return core.NewError(core.ErrorNative, "pull request ready promotion could not be verified")
		}
		return writeJSON(cmd.OutOrStdout(), prMutationEnvelope(id, "pr.ready", repo, n, row.URL))
	})
	pr.AddCommand(ready)

	var mergeMethod string
	var mergeYes bool
	merge := &cobra.Command{Use: "merge NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 {
			return core.NewError(core.ErrorUsage, "pull request number must be positive")
		}
		method := core.PullRequestMergeMethod(mergeMethod)
		if method != core.PullRequestMerge && method != core.PullRequestSquash && method != core.PullRequestRebase {
			return core.NewError(core.ErrorUsage, "--method must be merge, squash, or rebase")
		}
		if err := requireDestructiveOptIn(mergeYes); err != nil {
			return err
		}
		return withPullProvider(cmd, provider, host, repo, store, redactor, func(p core.PullRequestsV1, id core.ProviderID, owner, name string) error {
			mutations, ok := p.(core.PullRequestMutationsV1)
			if !ok {
				return core.NewError(core.ErrorUnsupported, "pull request merge is unsupported")
			}
			if err := mutations.MergePullRequest(cmd.Context(), owner, name, n, method); err != nil {
				return core.NewError(core.ErrorNative, "pull request merge failed")
			}
			row, err := p.GetPullRequest(cmd.Context(), owner, name, n)
			if err != nil {
				return core.NewError(core.ErrorNormalize, "merged pull request could not be read back")
			}
			return writeJSON(cmd.OutOrStdout(), prMutationEnvelope(id, "pr.merge", repo, n, row.URL))
		})
	}}
	merge.Flags().StringVar(&mergeMethod, "method", "merge", "merge, squash, or rebase")
	merge.Flags().BoolVar(&mergeYes, "yes", false, "confirm this destructive operation")
	pr.AddCommand(merge)

	var closeYes bool
	closeCmd := &cobra.Command{Use: "close NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 {
			return core.NewError(core.ErrorUsage, "pull request number must be positive")
		}
		if err := requireDestructiveOptIn(closeYes); err != nil {
			return err
		}
		return withPullProvider(cmd, provider, host, repo, store, redactor, func(p core.PullRequestsV1, id core.ProviderID, owner, name string) error {
			mutations, ok := p.(core.PullRequestMutationsV1)
			if !ok {
				return core.NewError(core.ErrorUnsupported, "pull request close is unsupported")
			}
			if err := mutations.ClosePullRequest(cmd.Context(), owner, name, n); err != nil {
				return core.NewError(core.ErrorNative, "pull request close failed")
			}
			row, err := p.GetPullRequest(cmd.Context(), owner, name, n)
			if err != nil {
				return core.NewError(core.ErrorNormalize, "closed pull request could not be read back")
			}
			return writeJSON(cmd.OutOrStdout(), prMutationEnvelope(id, "pr.close", repo, n, row.URL))
		})
	}}
	closeCmd.Flags().BoolVar(&closeYes, "yes", false, "confirm this destructive operation")
	pr.AddCommand(closeCmd)

	checkout := prNumberCommand("checkout", &provider, &host, &repo, store, redactor, func(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, owner, name string, n int) error {
		return checkoutPullRequest(cmd, p, id, normalizedHost(id, host), owner, name, n)
	})
	pr.AddCommand(checkout)
	root.AddCommand(pr)
}

func requireDestructiveOptIn(confirmed bool) error {
	if os.Getenv("SC_ALLOW_DESTRUCTIVE") != "1" {
		return core.NewError(core.ErrorUnsupported, "destructive operation requires SC_ALLOW_DESTRUCTIVE=1")
	}
	if !confirmed {
		return core.NewError(core.ErrorUnsupported, "destructive operation requires --yes")
	}
	return nil
}

// pullRequestOutput preserves the normalized command-contract representation of
// mergeability, which is an enum string rather than the provider API boolean.
type pullRequestOutput struct {
	core.PullRequest
	Mergeable *string `json:"mergeable"`
}

func newPullRequestOutput(row core.PullRequest) pullRequestOutput {
	var mergeable *string
	if row.Mergeable != nil {
		state := "CONFLICTING"
		if *row.Mergeable {
			state = "MERGEABLE"
		}
		mergeable = &state
	}
	return pullRequestOutput{PullRequest: row, Mergeable: mergeable}
}

func normalizePullRequestChecks(rows []core.PullRequestCheck) []core.PullRequestCheck {
	items := make([]core.PullRequestCheck, 0, len(rows))
	for _, row := range rows {
		state := strings.ToLower(row.State)
		switch state {
		case "success":
			row.State = "pass"
		case "failure", "timed_out", "action_required":
			row.State = "fail"
		case "cancelled":
			row.State = "cancel"
		case "skipped":
			row.State = "skip"
		case "queued", "in_progress", "pending":
			row.State = "pending"
		default:
			row.State = state
		}
		items = append(items, row)
	}
	return items
}

type pullRequestCommentOutput struct {
	ID        any    `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func newPullRequestCommentOutput(row core.PullRequestComment) pullRequestCommentOutput {
	var id any = row.ID
	if n, err := strconv.ParseInt(row.ID, 10, 64); err == nil {
		id = n
	}
	return pullRequestCommentOutput{ID: id, Author: row.Author, Body: row.Body, URL: row.URL, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

type prAction func(*cobra.Command, core.PullRequestsV1, core.ProviderID, string, string, int) error

func prNumberCommand(use string, provider, host, repo *string, store core.CredentialStore, redactor *core.Redactor, action prAction) *cobra.Command {
	return &cobra.Command{Use: use + " NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 {
			return core.NewError(core.ErrorUsage, "pull request number must be positive")
		}
		return withPullProvider(cmd, *provider, *host, *repo, store, redactor, func(p core.PullRequestsV1, id core.ProviderID, owner, name string) error {
			return action(cmd, p, id, owner, name, n)
		})
	}}
}

func withPullProvider(cmd *cobra.Command, raw, host, repo string, store core.CredentialStore, redactor *core.Redactor, fn func(core.PullRequestsV1, core.ProviderID, string, string) error) error {
	id, err := providerID(raw)
	if err != nil {
		return err
	}
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return core.NewError(core.ErrorUsage, "--repo must be OWNER/NAME")
	}
	host = normalizedHost(id, host)
	token, _, err := credential(cmd.Context(), id, host, store)
	if err != nil {
		return err
	}
	if token == "" {
		return core.NewError(core.ErrorAuthentication, "login first or provide a provider token in the environment")
	}
	redactor.AddSecret(token)
	p, err := makeProvider(id, host, token)
	if err != nil {
		return core.NewError(core.ErrorDetection, "invalid provider host")
	}
	pulls, ok := p.(core.PullRequestsV1)
	if !ok {
		return core.NewError(core.ErrorUnsupported, "pull request operations are unsupported")
	}
	return fn(pulls, id, parts[0], parts[1])
}

func readBodyFile(path string, allowRedacted bool) (string, error) {
	if path == "" {
		return "", core.NewError(core.ErrorUsage, "--body-file is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", core.NewError(core.ErrorMissing, "could not read body file")
	}
	body := string(b)
	if strings.Contains(body, "[redacted]") && !allowRedacted {
		return "", core.NewError(core.ErrorUsage, "body file contains [redacted]; restore its original text or pass --allow-redacted")
	}
	if strings.TrimSpace(body) == "" {
		return "", core.NewError(core.ErrorUsage, "body file must not be empty")
	}
	return body, nil
}

func prMutationEnvelope(id core.ProviderID, operation, repository string, number int, url string) map[string]any {
	return map[string]any{"provider": id, "operation": operation, "repository": repository, "number": number, "success": true, "url": url}
}

func checkoutPullRequest(cmd *cobra.Command, p core.PullRequestsV1, id core.ProviderID, host, owner, repo string, n int) error {
	if _, err := p.GetPullRequest(cmd.Context(), owner, repo, n); err != nil {
		return core.NewError(core.ErrorNative, "pull request checkout could not be verified")
	}
	branch := fmt.Sprintf("pr-%d", n)
	check := exec.CommandContext(cmd.Context(), "git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err := check.Run(); err == nil {
		return core.NewError(core.ErrorNative, "local branch pr-%d already exists; refusing to overwrite it", n)
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		return core.NewError(core.ErrorNative, "could not check local pull request branch")
	}
	originURL, err := exec.CommandContext(cmd.Context(), "git", "remote", "get-url", "origin").Output()
	if err != nil || !checkoutRemoteMatchesRepository(strings.TrimSpace(string(originURL)), id, host, owner, repo) {
		return core.NewError(core.ErrorNative, "origin remote does not match the selected provider repository")
	}
	remoteRef := fmt.Sprintf("refs/pull/%d/head:refs/remotes/origin/%s", n, branch)
	fetch := exec.CommandContext(cmd.Context(), "git", "fetch", "origin", remoteRef)
	if _, err := fetch.CombinedOutput(); err != nil {
		return core.NewError(core.ErrorNative, "pull request checkout fetch failed")
	}
	switchBranch := exec.CommandContext(cmd.Context(), "git", "switch", "--create", branch, "--track", "origin/"+branch)
	if _, err := switchBranch.CombinedOutput(); err != nil {
		return core.NewError(core.ErrorNative, "pull request checkout switch failed")
	}
	return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "pr.checkout", "repository": owner + "/" + repo, "number": n, "success": true})
}

func checkoutRemoteMatchesRepository(remoteURL string, id core.ProviderID, host, owner, repo string) bool {
	providerURL, err := url.Parse(host)
	if err != nil || providerURL.Host == "" {
		return false
	}
	expectedHost := strings.ToLower(providerURL.Host)
	if id == core.ProviderGitHub && strings.EqualFold(providerURL.Hostname(), "api.github.com") {
		expectedHost = "github.com"
		if port := providerURL.Port(); port != "" {
			expectedHost += ":" + port
		}
	}
	remoteHost, remotePath, ok := parseGitRemote(remoteURL)
	if !ok {
		return false
	}
	expectedPath := strings.Trim(owner, "/") + "/" + strings.Trim(repo, "/")
	remotePath = strings.TrimPrefix(strings.TrimSuffix(remotePath, "/"), "/")
	remotePath = strings.TrimSuffix(remotePath, ".git")
	return strings.EqualFold(remoteHost, expectedHost) && strings.EqualFold(remotePath, expectedPath)
}

func parseGitRemote(remoteURL string) (host, repoPath string, ok bool) {
	remoteURL = strings.TrimSpace(remoteURL)
	parsed, err := url.Parse(remoteURL)
	if err == nil && parsed.Scheme != "" {
		if parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http" && parsed.Scheme != "ssh") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", "", false
		}
		return strings.ToLower(parsed.Host), parsed.EscapedPath(), true
	}
	colon := strings.IndexByte(remoteURL, ':')
	if colon <= 0 || strings.Contains(remoteURL[:colon], "/") {
		return "", "", false
	}
	host = remoteURL[:colon]
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		host = host[at+1:]
	}
	if host == "" {
		return "", "", false
	}
	return strings.ToLower(host), remoteURL[colon+1:], true
}

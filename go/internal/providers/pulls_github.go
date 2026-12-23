package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

// Pull methods preserve GitHub pagination and draft behavior while normalizing results for core.
func (p *GitHub) ListPullRequests(ctx context.Context, owner, repo, state string, limit int) ([]core.PullRequest, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	if state == "" {
		state = "open"
	}
	out := []core.PullRequest{}
	pagesRead := 0
	for page := 1; ; page++ {
		rows, resp, err := p.client.PullRequests.List(ctx, owner, repo, &gh.PullRequestListOptions{State: state, ListOptions: gh.ListOptions{Page: page, PerPage: 100}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, row := range rows {
			out = append(out, normalizeGitHubPull(row))
			if len(out) == limit {
				return out, nil
			}
		}
		pagesRead++
		hasNextPage := resp != nil && resp.NextPage != 0
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *GitHub) GetPullRequest(ctx context.Context, owner, repo string, number int) (core.PullRequest, error) {
	r, _, err := p.client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	return normalizeGitHubPull(r), nil
}

func (p *GitHub) EditPullRequest(ctx context.Context, owner, repo string, number int, input core.PullRequestEdit) (core.PullRequest, error) {
	patch := &gh.PullRequest{}
	if input.Title != "" {
		patch.Title = &input.Title
	}
	patch.Body = input.Body
	r, _, err := p.client.PullRequests.Edit(ctx, owner, repo, number, patch)
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	return normalizeGitHubPull(r), nil
}

func (p *GitHub) CreatePullRequest(ctx context.Context, owner, repo string, input core.PullRequestInput) (core.PullRequest, error) {
	if len(input.Labels) > 0 {
		if _, err := p.ListLabels(ctx, owner, repo); err != nil {
			return core.PullRequest{}, err
		}
	}
	r, _, err := p.client.PullRequests.Create(ctx, owner, repo, gh.CreatePullRequest{Title: &input.Title, Body: &input.Body, Head: input.Head, Base: input.Base, Draft: &input.Draft})
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	if len(input.Labels) > 0 {
		if _, _, err := p.client.Issues.AddLabelsToIssue(ctx, owner, repo, r.GetNumber(), input.Labels); err != nil {
			return core.PullRequest{}, safeError(err)
		}
		r, _, err = p.client.PullRequests.Get(ctx, owner, repo, r.GetNumber())
		if err != nil {
			return core.PullRequest{}, safeError(err)
		}
	}
	return normalizeGitHubPull(r), nil
}

func (p *GitHub) ListPullRequestComments(ctx context.Context, owner, repo string, number int) ([]core.PullRequestComment, error) {
	out := []core.PullRequestComment{}
	pagesRead := 0
	for page := 1; ; page++ {
		rows, resp, err := p.client.Issues.ListComments(ctx, owner, repo, number, &gh.IssueListCommentsOptions{ListOptions: gh.ListOptions{Page: page, PerPage: 100}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, c := range rows {
			out = append(out, core.PullRequestComment{ID: strconv.FormatInt(c.GetID(), 10), Author: c.GetUser().GetLogin(), Body: c.GetBody(), URL: c.GetHTMLURL(), CreatedAt: c.GetCreatedAt().Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: c.GetUpdatedAt().Format("2006-01-02T15:04:05Z07:00")})
		}
		pagesRead++
		hasNextPage := resp != nil && resp.NextPage != 0
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *GitHub) CreatePullRequestComment(ctx context.Context, owner, repo string, number int, body string) (core.PullRequestComment, error) {
	c, _, err := p.client.Issues.CreateComment(ctx, owner, repo, number, gh.IssueCommentRequest{Body: body})
	if err != nil {
		return core.PullRequestComment{}, safeError(err)
	}
	return core.PullRequestComment{ID: strconv.FormatInt(c.GetID(), 10), Author: c.GetUser().GetLogin(), Body: c.GetBody(), URL: c.GetHTMLURL(), CreatedAt: c.GetCreatedAt().Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: c.GetUpdatedAt().Format("2006-01-02T15:04:05Z07:00")}, nil
}

func (p *GitHub) GetPullRequestDiff(ctx context.Context, owner, repo string, number int) (string, error) {
	diff, _, err := p.client.PullRequests.GetRaw(ctx, owner, repo, number, gh.RawOptions{Type: gh.Diff})
	if err != nil {
		return "", safeError(err)
	}
	return diff, nil
}

func (p *GitHub) ListPullRequestChecks(ctx context.Context, owner, repo string, number int) ([]core.PullRequestCheck, error) {
	r, _, err := p.client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return nil, safeError(err)
	}
	ref := r.GetHead().GetSHA()
	if ref == "" {
		return []core.PullRequestCheck{}, nil
	}
	out := []core.PullRequestCheck{}
	pagesRead := 0
	for page := 1; ; page++ {
		checks, response, err := p.client.Checks.ListCheckRunsForRef(ctx, owner, repo, ref, &gh.ListCheckRunsOptions{ListOptions: gh.ListOptions{Page: page, PerPage: 100}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, c := range checks.CheckRuns {
			state := c.GetConclusion()
			if state == "" {
				state = c.GetStatus()
			}
			workflow := ""
			if c.GetApp() != nil {
				workflow = c.GetApp().GetName()
			}
			out = append(out, core.PullRequestCheck{Name: c.GetName(), State: state, URL: c.GetHTMLURL(), Workflow: workflow})
		}
		pagesRead++
		hasNextPage := response != nil && response.NextPage != 0
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *GitHub) MarkPullRequestReady(ctx context.Context, owner, repo string, number int) error {
	current, _, err := p.client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return safeError(err)
	}
	query := `mutation MarkReady($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`
	endpoint := strings.TrimRight(p.host, "/") + "/api/graphql"
	if p.host == "https://api.github.com" {
		endpoint = p.host + "/graphql"
	}
	request, err := p.client.NewRequest(ctx, "POST", endpoint, map[string]any{"query": query, "variables": map[string]string{"id": current.GetNodeID()}})
	if err != nil {
		return fmt.Errorf("GitHub pull request promotion failed")
	}
	var result struct {
		Data struct {
			Mark struct {
				PullRequest struct {
					IsDraft bool `json:"isDraft"`
				} `json:"pullRequest"`
			} `json:"markPullRequestReadyForReview"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if _, err := p.client.Do(request, &result); err != nil || len(result.Errors) != 0 || result.Data.Mark.PullRequest.IsDraft {
		return fmt.Errorf("GitHub pull request promotion failed")
	}
	verified, _, err := p.client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return safeError(err)
	}
	if verified.GetDraft() {
		return fmt.Errorf("GitHub pull request remains draft after promotion")
	}
	return nil
}

func normalizeGitHubPull(r *gh.PullRequest) core.PullRequest {
	var draft, mergeable *bool
	if r.Draft != nil {
		v := *r.Draft
		draft = &v
	}
	if r.Mergeable != nil {
		v := *r.Mergeable
		mergeable = &v
	}
	base, head := "", ""
	if r.Base != nil {
		base = r.Base.GetRef()
	}
	if r.Head != nil {
		head = r.Head.GetRef()
	}
	labels := []string{}
	for _, label := range r.Labels {
		labels = append(labels, label.GetName())
	}
	return core.PullRequest{Number: r.GetNumber(), Title: r.GetTitle(), Body: r.GetBody(), State: r.GetState(), Author: r.GetUser().GetLogin(), URL: r.GetHTMLURL(), Labels: labels, CreatedAt: r.GetCreatedAt().Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: r.GetUpdatedAt().Format("2006-01-02T15:04:05Z07:00"), Base: base, Head: head, Draft: draft, Mergeable: mergeable}
}

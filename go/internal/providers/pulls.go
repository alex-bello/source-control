package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

var _ core.PullRequestsV1 = (*GitHub)(nil)
var _ core.PullRequestsV1 = (*Forgejo)(nil)

func (p *GitHub) ListPullRequests(ctx context.Context, owner, repo, state string) ([]core.PullRequest, error) {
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

func (p *Forgejo) ListPullRequests(_ context.Context, owner, repo, state string) ([]core.PullRequest, error) {
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" && state != "all" {
		return nil, fmt.Errorf("invalid pull request state")
	}
	out := []core.PullRequest{}
	pagesRead := 0
	for page := 1; ; page++ {
		rows, resp, err := p.client.ListRepoPullRequests(owner, repo, forgejo.ListPullRequestsOptions{State: forgejo.StateType(state), ListOptions: forgejo.ListOptions{Page: page, PageSize: 50}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, row := range rows {
			out = append(out, normalizeForgejoPull(row))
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
func (p *Forgejo) GetPullRequest(_ context.Context, owner, repo string, number int) (core.PullRequest, error) {
	r, _, err := p.client.GetPullRequest(owner, repo, int64(number))
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	return normalizeForgejoPull(r), nil
}
func (p *Forgejo) EditPullRequest(_ context.Context, owner, repo string, number int, input core.PullRequestEdit) (core.PullRequest, error) {
	title := input.Title
	if title == "" {
		current, _, err := p.client.GetPullRequest(owner, repo, int64(number))
		if err != nil {
			return core.PullRequest{}, safeError(err)
		}
		title = current.Title
	}
	r, _, err := p.client.EditPullRequest(owner, repo, int64(number), forgejo.EditPullRequestOption{Title: title, Body: input.Body})
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	return normalizeForgejoPull(r), nil
}
func (p *Forgejo) CreatePullRequest(_ context.Context, owner, repo string, input core.PullRequestInput) (core.PullRequest, error) {
	title := input.Title
	if input.Draft && !hasWIPPrefix(title) {
		title = wipPrefixes()[0] + " " + title
	}
	var labelIDs []int64
	if len(input.Labels) > 0 {
		labels, _, err := p.client.ListRepoLabels(owner, repo, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: 1, PageSize: 100}})
		if err != nil {
			return core.PullRequest{}, safeError(err)
		}
		for _, name := range input.Labels {
			found := false
			for _, label := range labels {
				if label.Name == name {
					labelIDs = append(labelIDs, label.ID)
					found = true
					break
				}
			}
			if !found {
				return core.PullRequest{}, fmt.Errorf("pull request label not found")
			}
		}
	}
	r, _, err := p.client.CreatePullRequest(owner, repo, forgejo.CreatePullRequestOption{Title: title, Body: input.Body, Head: input.Head, Base: input.Base, Labels: labelIDs})
	if err != nil {
		return core.PullRequest{}, safeError(err)
	}
	return normalizeForgejoPull(r), nil
}
func (p *Forgejo) ListPullRequestComments(ctx context.Context, owner, repo string, number int) ([]core.PullRequestComment, error) {
	out := []core.PullRequestComment{}
	pagesRead := 0
	for page := 1; ; page++ {
		endpoint := fmt.Sprintf("%s/api/v1/repos/%s/%s/issues/%d/comments?page=%d&limit=50", strings.TrimRight(p.host, "/"), url.PathEscape(owner), url.PathEscape(repo), number, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, safeError(err)
		}
		req.Header.Set("Accept", "application/json")
		if p.token != "" {
			req.Header.Set("Authorization", "token "+p.token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, safeError(err)
		}
		var rows []*forgejo.Comment
		decodeErr := json.NewDecoder(resp.Body).Decode(&rows)
		resp.Body.Close()
		if decodeErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("provider request failed")
		}
		for _, c := range rows {
			author := ""
			if c.Poster != nil {
				author = c.Poster.UserName
			}
			out = append(out, core.PullRequestComment{ID: strconv.FormatInt(c.ID, 10), Author: author, Body: c.Body, URL: c.HTMLURL, CreatedAt: c.Created.Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: c.Updated.Format("2006-01-02T15:04:05Z07:00")})
		}
		pagesRead++
		hasNextPage := len(rows) == 50
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (p *Forgejo) CreatePullRequestComment(_ context.Context, owner, repo string, number int, body string) (core.PullRequestComment, error) {
	c, _, err := p.client.CreateIssueComment(owner, repo, int64(number), forgejo.CreateIssueCommentOption{Body: body})
	if err != nil {
		return core.PullRequestComment{}, safeError(err)
	}
	author := ""
	if c.Poster != nil {
		author = c.Poster.UserName
	}
	return core.PullRequestComment{ID: strconv.FormatInt(c.ID, 10), Author: author, Body: c.Body, URL: c.HTMLURL, CreatedAt: c.Created.Format("2006-01-02T15:04:05Z07:00"), UpdatedAt: c.Updated.Format("2006-01-02T15:04:05Z07:00")}, nil
}
func (p *Forgejo) GetPullRequestDiff(_ context.Context, owner, repo string, number int) (string, error) {
	b, _, err := p.client.GetPullRequestDiff(owner, repo, int64(number), forgejo.PullRequestDiffOptions{})
	if err != nil {
		return "", safeError(err)
	}
	return string(b), nil
}
func (p *Forgejo) ListPullRequestChecks(_ context.Context, owner, repo string, number int) ([]core.PullRequestCheck, error) {
	r, _, err := p.client.GetPullRequest(owner, repo, int64(number))
	if err != nil {
		return nil, safeError(err)
	}
	if r.Head == nil || r.Head.Sha == "" {
		return []core.PullRequestCheck{}, nil
	}
	status, _, err := p.client.GetCombinedStatus(owner, repo, r.Head.Sha)
	if err != nil {
		return nil, safeError(err)
	}
	out := []core.PullRequestCheck{}
	for _, c := range status.Statuses {
		out = append(out, core.PullRequestCheck{Name: c.Context, State: string(c.State), URL: c.TargetURL, Workflow: c.Context})
	}
	return out, nil
}
func (p *Forgejo) MarkPullRequestReady(ctx context.Context, owner, repo string, number int) error {
	pr, err := p.GetPullRequest(ctx, owner, repo, number)
	if err != nil {
		return err
	}
	title, changed := removeWIPPrefix(pr.Title)
	if !changed {
		return fmt.Errorf("pull request is not marked draft by a supported WIP title prefix")
	}
	if _, _, err := p.client.EditPullRequest(owner, repo, int64(number), forgejo.EditPullRequestOption{Title: title}); err != nil {
		return safeError(err)
	}
	verified, err := p.GetPullRequest(ctx, owner, repo, number)
	if err != nil {
		return err
	}
	if verified.Draft != nil && *verified.Draft {
		return fmt.Errorf("Forgejo pull request remains draft after title promotion")
	}
	return nil
}

func wipPrefixes() []string {
	if configured := strings.TrimSpace(os.Getenv("SC_WIP_PREFIXES")); configured != "" {
		out := []string{}
		for _, prefix := range strings.Split(configured, ",") {
			if prefix = strings.TrimSpace(prefix); prefix != "" {
				out = append(out, prefix)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{"WIP:", "[WIP]"}
}
func hasWIPPrefix(title string) bool { _, found := removeWIPPrefix(title); return found }
func removeWIPPrefix(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	for _, prefix := range wipPrefixes() {
		if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(prefix)) {
			return strings.TrimSpace(trimmed[len(prefix):]), true
		}
	}
	return title, false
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
func normalizeForgejoPull(r *forgejo.PullRequest) core.PullRequest {
	if r == nil {
		return core.PullRequest{}
	}
	var draft, mergeable *bool
	d := r.Draft
	draft = &d
	m := r.Mergeable
	mergeable = &m
	base, head := "", ""
	if r.Base != nil {
		base = r.Base.Ref
	}
	if r.Head != nil {
		head = r.Head.Ref
	}
	author := ""
	if r.Poster != nil {
		author = r.Poster.UserName
	}
	labels := []string{}
	for _, label := range r.Labels {
		if label != nil {
			labels = append(labels, label.Name)
		}
	}
	created, updated := "", ""
	if r.Created != nil {
		created = r.Created.Format("2006-01-02T15:04:05Z07:00")
	}
	if r.Updated != nil {
		updated = r.Updated.Format("2006-01-02T15:04:05Z07:00")
	}
	return core.PullRequest{Number: int(r.Index), Title: r.Title, Body: r.Body, State: string(r.State), Author: author, URL: r.HTMLURL, Labels: labels, CreatedAt: created, UpdatedAt: updated, Base: base, Head: head, Draft: draft, Mergeable: mergeable}
}

package providers

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

func (p *GitHub) ListIssues(ctx context.Context, owner, repo string, f core.IssueFilter) ([]core.Issue, error) {
	out := []core.Issue{}
	page, size := f.Page, f.Limit
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 30
	}
	pagesRead := 0
	for {
		rows, resp, err := p.client.Issues.ListByRepo(ctx, owner, repo, &gh.IssueListByRepoOptions{State: f.State, ListOptions: gh.ListOptions{Page: page, PerPage: size}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, v := range rows {
			if v.IsPullRequest() {
				continue
			}
			out = append(out, ghIssue(v))
		}
		pagesRead++
		if resp.NextPage == 0 {
			break
		}
		if err := checkPaginationLimit(pagesRead, true); err != nil {
			return nil, err
		}
		page = resp.NextPage
	}
	return out, nil
}
func (p *GitHub) GetIssue(ctx context.Context, o, r string, n int64) (core.Issue, error) {
	v, _, err := p.client.Issues.Get(ctx, o, r, int(n))
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return ghIssue(v), nil
}
func (p *GitHub) CreateIssue(ctx context.Context, o, r string, in core.IssueInput) (core.Issue, error) {
	v, _, err := p.client.Issues.Create(ctx, o, r, gh.CreateIssueRequest{Title: in.Title, Body: &in.Body, Labels: in.Labels})
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return ghIssue(v), nil
}
func (p *GitHub) EditIssue(ctx context.Context, o, r string, n int64, in core.IssueInput) (core.Issue, error) {
	req := gh.UpdateIssueRequest{}
	if in.HasTitle {
		req.Title = &in.Title
	}
	if in.HasBody {
		req.Body = &in.Body
	}
	if len(in.Labels) > 0 {
		req.Labels = in.Labels
	}
	v, _, err := p.client.Issues.Update(ctx, o, r, int(n), req)
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return ghIssue(v), nil
}
func (p *GitHub) SetIssueState(ctx context.Context, o, r string, n int64, state string) (core.Issue, error) {
	v, _, err := p.client.Issues.Update(ctx, o, r, int(n), gh.UpdateIssueRequest{State: &state})
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return ghIssue(v), nil
}
func (p *GitHub) ListIssueComments(ctx context.Context, o, r string, n int64, f core.IssueFilter) ([]core.IssueComment, error) {
	out := []core.IssueComment{}
	page, size := f.Page, f.Limit
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 30
	}
	pagesRead := 0
	for {
		rows, resp, err := p.client.Issues.ListComments(ctx, o, r, int(n), &gh.IssueListCommentsOptions{ListOptions: gh.ListOptions{Page: page, PerPage: size}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, v := range rows {
			out = append(out, core.IssueComment{ID: v.GetID(), Body: v.GetBody(), Author: v.GetUser().GetLogin(), URL: v.GetHTMLURL(), CreatedAt: v.GetCreatedAt().Format(time.RFC3339), UpdatedAt: v.GetUpdatedAt().Format(time.RFC3339)})
		}
		pagesRead++
		if resp.NextPage == 0 {
			break
		}
		if err := checkPaginationLimit(pagesRead, true); err != nil {
			return nil, err
		}
		page = resp.NextPage
	}
	return out, nil
}
func (p *GitHub) CreateIssueComment(ctx context.Context, o, r string, n int64, body string) (core.IssueComment, error) {
	v, _, err := p.client.Issues.CreateComment(ctx, o, r, int(n), gh.IssueCommentRequest{Body: body})
	if err != nil {
		return core.IssueComment{}, safeError(err)
	}
	return core.IssueComment{ID: v.GetID(), Body: v.GetBody(), Author: v.GetUser().GetLogin(), URL: v.GetHTMLURL()}, nil
}
func (p *GitHub) AddIssueLabel(ctx context.Context, o, r string, n int64, label string) error {
	labels := []*gh.Label{}
	pagesRead := 0
	for page := 1; ; page++ {
		rows, resp, e := p.client.Issues.ListLabels(ctx, o, r, &gh.ListOptions{PerPage: 100, Page: page})
		if e != nil {
			return safeError(e)
		}
		labels = append(labels, rows...)
		pagesRead++
		if resp.NextPage == 0 {
			break
		}
		if err := checkPaginationLimit(pagesRead, true); err != nil {
			return err
		}
	}
	name := ""
	for _, l := range labels {
		if label == l.GetName() || label == fmt.Sprint(l.GetID()) {
			name = l.GetName()
			break
		}
	}
	if name == "" {
		return fmt.Errorf("label not found")
	}
	_, _, err := p.client.Issues.AddLabelsToIssue(ctx, o, r, int(n), []string{name})
	if err != nil {
		return safeError(err)
	}
	assigned, _, err := p.client.Issues.ListLabelsByIssue(ctx, o, r, int(n), nil)
	if err != nil {
		return safeError(err)
	}
	for _, l := range assigned {
		if l.GetName() == name {
			return nil
		}
	}
	return fmt.Errorf("label addition could not be verified")
}
func (p *GitHub) RemoveIssueLabel(ctx context.Context, o, r string, n int64, id string) error {
	labels, _, err := p.client.Issues.ListLabelsByIssue(ctx, o, r, int(n), nil)
	if err != nil {
		return safeError(err)
	}
	for _, l := range labels {
		if id == l.GetNodeID() || id == fmt.Sprint(l.GetID()) || id == l.GetName() {
			_, err := p.client.Issues.RemoveLabelForIssue(ctx, o, r, int(n), l.GetName())
			if err != nil {
				return safeError(err)
			}
			assigned, _, err := p.client.Issues.ListLabelsByIssue(ctx, o, r, int(n), nil)
			if err != nil {
				return safeError(err)
			}
			for _, v := range assigned {
				if v.GetName() == l.GetName() {
					return fmt.Errorf("label removal could not be verified")
				}
			}
			return nil
		}
	}
	return fmt.Errorf("label not found")
}

func (p *Forgejo) ListIssues(ctx context.Context, o, r string, f core.IssueFilter) ([]core.Issue, error) {
	out := []core.Issue{}
	page, size := f.Page, f.Limit
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 30
	}
	state := forgejo.StateType(f.State)
	pagesRead := 0
	for {
		rows, resp, err := p.client.ListRepoIssues(o, r, forgejo.ListIssueOption{State: state, ListOptions: forgejo.ListOptions{Page: page, PageSize: size}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, v := range rows {
			if v.PullRequest != nil {
				continue
			}
			out = append(out, forgejoIssue(v))
		}
		pagesRead++
		hasNextPage := resp != nil && resp.NextPage != 0
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
		page = resp.NextPage
	}
	return out, nil
}
func (p *Forgejo) GetIssue(_ context.Context, o, r string, n int64) (core.Issue, error) {
	v, _, err := p.client.GetIssue(o, r, n)
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return forgejoIssue(v), nil
}
func (p *Forgejo) CreateIssue(_ context.Context, o, r string, in core.IssueInput) (core.Issue, error) {
	ids, err := p.forgejoLabelIDs(o, r, in.Labels)
	if err != nil {
		return core.Issue{}, err
	}
	v, _, err := p.client.CreateIssue(o, r, forgejo.CreateIssueOption{Title: in.Title, Body: in.Body, Labels: ids})
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return forgejoIssue(v), nil
}
func (p *Forgejo) EditIssue(_ context.Context, o, r string, n int64, in core.IssueInput) (core.Issue, error) {
	opt := forgejo.EditIssueOption{}
	if in.HasTitle {
		opt.Title = in.Title
	}
	if in.HasBody {
		body := in.Body
		opt.Body = &body
	}
	v, _, err := p.client.EditIssue(o, r, n, opt)
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return forgejoIssue(v), nil
}
func (p *Forgejo) SetIssueState(_ context.Context, o, r string, n int64, state string) (core.Issue, error) {
	s := forgejo.StateType(state)
	v, _, err := p.client.EditIssue(o, r, n, forgejo.EditIssueOption{State: &s})
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	return forgejoIssue(v), nil
}
func (p *Forgejo) ListIssueComments(_ context.Context, o, r string, n int64, f core.IssueFilter) ([]core.IssueComment, error) {
	out := []core.IssueComment{}
	page, size := f.Page, f.Limit
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 50
	}
	pagesRead := 0
	for {
		rows, resp, err := p.client.ListRepoIssueComments(o, r, forgejo.ListRepoIssueCommentOptions{ListOptions: forgejo.ListOptions{Page: page, PageSize: size}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, v := range rows {
			if v.IssueURL == "" || !strings.HasSuffix(v.IssueURL, fmt.Sprintf("/issues/%d", n)) {
				continue
			}
			author := ""
			if v.Poster != nil {
				author = v.Poster.UserName
			}
			out = append(out, core.IssueComment{ID: v.ID, Body: v.Body, Author: author, URL: v.HTMLURL, CreatedAt: v.Created.Format(time.RFC3339), UpdatedAt: v.Updated.Format(time.RFC3339)})
		}
		pagesRead++
		hasNextPage := resp != nil && resp.NextPage != 0
		if !hasNextPage {
			break
		}
		if err := checkPaginationLimit(pagesRead, hasNextPage); err != nil {
			return nil, err
		}
		page = resp.NextPage
	}
	return out, nil
}
func (p *Forgejo) CreateIssueComment(_ context.Context, o, r string, n int64, body string) (core.IssueComment, error) {
	v, _, err := p.client.CreateIssueComment(o, r, n, forgejo.CreateIssueCommentOption{Body: body})
	if err != nil {
		return core.IssueComment{}, safeError(err)
	}
	author := ""
	if v.Poster != nil {
		author = v.Poster.UserName
	}
	return core.IssueComment{ID: v.ID, Body: v.Body, Author: author, URL: v.HTMLURL, CreatedAt: v.Created.Format(time.RFC3339), UpdatedAt: v.Updated.Format(time.RFC3339)}, nil
}
func (p *Forgejo) AddIssueLabel(_ context.Context, o, r string, n int64, label string) error {
	id, err := p.resolveForgejoLabel(o, r, label)
	if err != nil {
		return err
	}
	_, _, err = p.client.AddIssueLabels(o, r, n, forgejo.IssueLabelsOption{Labels: []int64{id}})
	if err != nil {
		return safeError(err)
	}
	assigned, _, err := p.client.GetIssueLabels(o, r, n, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: 1, PageSize: 100}})
	if err != nil {
		return safeError(err)
	}
	for _, v := range assigned {
		if v.ID == id {
			return nil
		}
	}
	return fmt.Errorf("label addition could not be verified")
}
func (p *Forgejo) RemoveIssueLabel(_ context.Context, o, r string, n int64, label string) error {
	id, err := strconv.ParseInt(label, 10, 64)
	if err != nil {
		id, err = p.resolveForgejoLabel(o, r, label)
		if err != nil {
			return err
		}
	}
	_, err = p.client.DeleteIssueLabel(o, r, n, id)
	if err != nil {
		return safeError(err)
	}
	assigned, _, err := p.client.GetIssueLabels(o, r, n, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: 1, PageSize: 100}})
	if err != nil {
		return safeError(err)
	}
	for _, v := range assigned {
		if v.ID == id {
			return fmt.Errorf("label removal could not be verified")
		}
	}
	return nil
}
func (p *Forgejo) resolveForgejoLabel(o, r, label string) (int64, error) {
	rows, err := p.ListLabels(context.Background(), o, r)
	if err != nil {
		return 0, err
	}
	for _, v := range rows {
		if v.ID == label || v.Name == label {
			return strconv.ParseInt(v.ID, 10, 64)
		}
	}
	return 0, fmt.Errorf("label not found")
}
func (p *Forgejo) forgejoLabelIDs(o, r string, names []string) ([]int64, error) {
	ids := []int64{}
	for _, name := range names {
		id, e := p.resolveForgejoLabel(o, r, name)
		if e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, nil
}
func ghIssue(v *gh.Issue) core.Issue {
	labels := []string{}
	for _, l := range v.Labels {
		labels = append(labels, l.GetName())
	}
	return core.Issue{Number: int64(v.GetNumber()), Title: v.GetTitle(), Body: v.GetBody(), State: v.GetState(), Author: v.GetUser().GetLogin(), URL: v.GetHTMLURL(), Labels: labels, CreatedAt: v.GetCreatedAt().Format(time.RFC3339), UpdatedAt: v.GetUpdatedAt().Format(time.RFC3339)}
}
func forgejoIssue(v *forgejo.Issue) core.Issue {
	labels := []string{}
	author := ""
	if v.Poster != nil {
		author = v.Poster.UserName
	}
	for _, l := range v.Labels {
		labels = append(labels, l.Name)
	}
	return core.Issue{Number: v.Index, Title: v.Title, Body: v.Body, State: string(v.State), Author: author, URL: v.HTMLURL, Labels: labels, CreatedAt: v.Created.Format(time.RFC3339), UpdatedAt: v.Updated.Format(time.RFC3339)}
}

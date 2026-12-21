package providers

import (
	"context"
	"fmt"
	"time"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

// Issue methods translate GitHub issues and comments into core types and filter pull requests from issue results.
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

func ghIssue(v *gh.Issue) core.Issue {
	labels := []string{}
	for _, l := range v.Labels {
		labels = append(labels, l.GetName())
	}
	return core.Issue{Number: int64(v.GetNumber()), Title: v.GetTitle(), Body: v.GetBody(), State: v.GetState(), Author: v.GetUser().GetLogin(), URL: v.GetHTMLURL(), Labels: labels, CreatedAt: v.GetCreatedAt().Format(time.RFC3339), UpdatedAt: v.GetUpdatedAt().Format(time.RFC3339)}
}

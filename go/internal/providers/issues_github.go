package providers

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

func matchesAnyLabel(got, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, expected := range want {
		for _, actual := range got {
			if actual == expected {
				return true
			}
		}
	}
	return false
}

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
			item := ghIssue(v)
			if !matchesAnyLabel(item.Labels, f.Labels) {
				continue
			}
			out = append(out, item)
			if len(out) >= size {
				return out, nil
			}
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
	resolved, err := p.resolveGitHubLabelNames(ctx, o, r, in.Labels)
	if err != nil {
		return core.Issue{}, err
	}
	v, _, err := p.client.Issues.Create(ctx, o, r, gh.CreateIssueRequest{Title: in.Title, Body: &in.Body, Labels: resolved})
	if err != nil {
		return core.Issue{}, safeError(err)
	}
	created := ghIssue(v)
	if len(in.Labels) > 0 {
		readback, e := p.GetIssue(ctx, o, r, created.Number)
		if e != nil {
			return core.Issue{}, safeError(e)
		}
		created = readback
	}
	for _, name := range in.Labels {
		if !containsString(created.Labels, name) {
			return core.Issue{}, fmt.Errorf("created issue labels could not be verified")
		}
	}
	return created, nil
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
	names, err := p.resolveGitHubLabelNames(ctx, o, r, []string{label})
	if err != nil {
		return err
	}
	name := names[0]
	beforeRows, err := p.allIssueLabels(ctx, o, r, n)
	if err != nil {
		return err
	}
	before := map[string]bool{}
	for _, row := range beforeRows {
		before[row.GetNodeID()] = true
	}
	_, _, err = p.client.Issues.AddLabelsToIssue(ctx, o, r, int(n), []string{name})
	if err != nil {
		return safeError(err)
	}
	assigned, err := p.allIssueLabels(ctx, o, r, n)
	if err != nil {
		return safeError(err)
	}
	after := map[string]bool{}
	for _, l := range assigned {
		after[l.GetNodeID()] = true
	}
	labelID := ""
	all, _ := p.ListLabels(ctx, o, r)
	for _, l := range all {
		if l.Name == name {
			labelID = l.ID
		}
	}
	if labelID == "" || !after[labelID] {
		return fmt.Errorf("label addition could not be verified")
	}
	before[labelID] = true
	return sameLabelSet(before, after)
}

func (p *GitHub) RemoveIssueLabel(ctx context.Context, o, r string, n int64, id string) error {
	labels, err := p.allIssueLabels(ctx, o, r, n)
	if err != nil {
		return safeError(err)
	}
	for _, l := range labels {
		if id == l.GetNodeID() || id == fmt.Sprint(l.GetID()) || id == l.GetName() {
			_, err := p.client.Issues.RemoveLabelForIssue(ctx, o, r, int(n), l.GetName())
			if err != nil {
				return safeError(err)
			}
			assigned, err := p.allIssueLabels(ctx, o, r, n)
			if err != nil {
				return safeError(err)
			}
			before := map[string]bool{}
			for _, v := range labels {
				if v.GetNodeID() != l.GetNodeID() {
					before[v.GetNodeID()] = true
				}
			}
			after := map[string]bool{}
			for _, v := range assigned {
				after[v.GetNodeID()] = true
			}
			return sameLabelSet(before, after)
		}
	}
	return fmt.Errorf("label not found")
}

func (p *GitHub) resolveGitHubLabelNames(ctx context.Context, o, r string, names []string) ([]string, error) {
	if len(names) == 0 {
		return []string{}, nil
	}
	rows, err := p.ListScopedLabels(ctx, o, r, "all")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		matchedNames := map[string]bool{}
		for _, row := range rows {
			if row.Name == name || row.ID == name {
				matchedNames[row.Name] = true
			}
		}
		if _, numeric := strconv.ParseInt(name, 10, 64); numeric == nil {
			for page := 1; ; page++ {
				labels, response, err := p.client.Issues.ListLabels(ctx, o, r, &gh.ListOptions{PerPage: 100, Page: page})
				if err != nil {
					return nil, safeError(err)
				}
				for _, label := range labels {
					if fmt.Sprint(label.GetID()) == name {
						matchedNames[label.GetName()] = true
					}
				}
				if response.NextPage == 0 {
					break
				}
				if err := checkPaginationLimit(page, true); err != nil {
					return nil, err
				}
			}
		}
		if len(matchedNames) == 0 {
			return nil, fmt.Errorf("label not found")
		}
		if len(matchedNames) != 1 {
			return nil, fmt.Errorf("label name is ambiguous")
		}
		for match := range matchedNames {
			out = append(out, match)
		}
	}
	return out, nil
}
func (p *GitHub) allIssueLabels(ctx context.Context, o, r string, n int64) ([]*gh.Label, error) {
	out := []*gh.Label{}
	for page := 1; ; page++ {
		rows, resp, err := p.client.Issues.ListLabelsByIssue(ctx, o, r, int(n), &gh.ListOptions{Page: page, PerPage: 100})
		if err != nil {
			return nil, safeError(err)
		}
		out = append(out, rows...)
		if resp.NextPage == 0 {
			break
		}
		if err := checkPaginationLimit(page, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func sameLabelSet(a, b map[string]bool) error {
	if len(a) != len(b) {
		return fmt.Errorf("issue label mutation changed unrelated labels")
	}
	for k := range a {
		if !b[k] {
			return fmt.Errorf("issue label mutation could not be verified")
		}
	}
	return nil
}
func containsString(rows []string, value string) bool {
	for _, row := range rows {
		if row == value {
			return true
		}
	}
	return false
}

func ghIssue(v *gh.Issue) core.Issue {
	labels := []string{}
	for _, l := range v.Labels {
		labels = append(labels, l.GetName())
	}
	return core.Issue{Number: int64(v.GetNumber()), Title: v.GetTitle(), Body: v.GetBody(), State: v.GetState(), Author: v.GetUser().GetLogin(), URL: v.GetHTMLURL(), Labels: labels, CreatedAt: v.GetCreatedAt().Format(time.RFC3339), UpdatedAt: v.GetUpdatedAt().Format(time.RFC3339)}
}

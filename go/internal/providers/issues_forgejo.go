package providers

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
)

// Issue methods translate Forgejo issues and comments into core types and filter pull requests from issue results.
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
			item := forgejoIssue(v)
			if !matchesAnyLabel(item.Labels, f.Labels) {
				continue
			}
			out = append(out, item)
			if len(out) >= size {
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
	created := forgejoIssue(v)
	if len(in.Labels) > 0 {
		readback, e := p.GetIssue(context.Background(), o, r, created.Number)
		if e != nil {
			return core.Issue{}, e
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
	before, err := p.allForgejoIssueLabels(o, r, n)
	if err != nil {
		return safeError(err)
	}
	_, _, err = p.client.AddIssueLabels(o, r, n, forgejo.IssueLabelsOption{Labels: []int64{id}})
	if err != nil {
		return safeError(err)
	}
	assigned, err := p.allForgejoIssueLabels(o, r, n)
	if err != nil {
		return safeError(err)
	}
	beforeSet := map[string]bool{}
	for _, v := range before {
		beforeSet[strconv.FormatInt(v.ID, 10)] = true
	}
	afterSet := map[string]bool{}
	for _, v := range assigned {
		afterSet[strconv.FormatInt(v.ID, 10)] = true
	}
	beforeSet[strconv.FormatInt(id, 10)] = true
	return sameLabelSet(beforeSet, afterSet)
}

func (p *Forgejo) RemoveIssueLabel(_ context.Context, o, r string, n int64, label string) error {
	id, err := strconv.ParseInt(label, 10, 64)
	if err != nil {
		id, err = p.resolveForgejoLabel(o, r, label)
		if err != nil {
			return err
		}
	}
	before, err := p.allForgejoIssueLabels(o, r, n)
	if err != nil {
		return safeError(err)
	}
	_, err = p.client.DeleteIssueLabel(o, r, n, id)
	if err != nil {
		return safeError(err)
	}
	assigned, err := p.allForgejoIssueLabels(o, r, n)
	if err != nil {
		return safeError(err)
	}
	beforeSet := map[string]bool{}
	for _, v := range before {
		if v.ID != id {
			beforeSet[strconv.FormatInt(v.ID, 10)] = true
		}
	}
	afterSet := map[string]bool{}
	for _, v := range assigned {
		afterSet[strconv.FormatInt(v.ID, 10)] = true
	}
	return sameLabelSet(beforeSet, afterSet)
}

func (p *Forgejo) resolveForgejoLabel(o, r, label string) (int64, error) {
	rows, err := p.ListScopedLabels(context.Background(), o, r, "all")
	if err != nil {
		return 0, err
	}
	match := ""
	count := 0
	for _, v := range rows {
		if v.ID == label || v.Name == label {
			match = v.ID
			count++
		}
	}
	if count > 1 {
		return 0, fmt.Errorf("label name is ambiguous")
	}
	if count == 1 {
		return strconv.ParseInt(match, 10, 64)
	}
	return 0, fmt.Errorf("label not found")
}

func (p *Forgejo) allForgejoIssueLabels(o, r string, n int64) ([]*forgejo.Label, error) {
	out := []*forgejo.Label{}
	for page := 1; ; page++ {
		rows, response, err := p.client.GetIssueLabels(o, r, n, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: page, PageSize: 100}})
		if err != nil {
			return nil, safeError(err)
		}
		out = append(out, rows...)
		hasNext := response != nil && response.NextPage != 0
		if !hasNext {
			break
		}
		if err := checkPaginationLimit(page, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *Forgejo) forgejoLabelIDs(o, r string, names []string) ([]int64, error) {
	if len(names) == 0 {
		return []int64{}, nil
	}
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

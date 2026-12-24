package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
)

// Forgejo implements the core provider contracts. Convert Forgejo SDK results to core types here, keep pagination within the shared cap, sanitize failures with safeError, and verify mutations by reading them back where required. Several Forgejo SDK methods do not accept contexts; preserve those call patterns.
type Forgejo struct {
	host   string
	token  string
	client *forgejo.Client
}

func NewForgejo(host, token string) (*Forgejo, error) {
	host = strings.TrimRight(host, "/")
	if err := ValidateProviderHost(host); err != nil {
		return nil, err
	}
	c, err := forgejo.NewClient(host, forgejo.SetToken(token))
	if err != nil {
		return nil, fmt.Errorf("configure Forgejo client: %w", err)
	}
	return &Forgejo{host: host, token: token, client: c}, nil
}

func (p *Forgejo) ContractVersion() int { return core.ProviderContractVersion }

func (p *Forgejo) Identity() core.ProviderIdentity {
	return core.ProviderIdentity{ID: core.ProviderForgejo, Host: p.host}
}

func (p *Forgejo) Capabilities(context.Context) (core.CapabilitySet, error) {
	return core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true, PullMerge: true, PullClose: true, ReleaseCreate: true}, nil
}

func (p *Forgejo) ValidateToken(context.Context) (string, error) {
	u, _, err := p.client.GetMyUserInfo()
	if err != nil {
		return "", safeError(err)
	}
	return u.UserName, nil
}

func (p *Forgejo) GetRepository(ctx context.Context, owner, repo string) (core.Repository, error) {
	endpoint := p.host + "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return core.Repository{}, fmt.Errorf("configure Forgejo repository request")
	}
	if p.token != "" {
		req.Header.Set("Authorization", "token "+p.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return core.Repository{}, safeError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return core.Repository{}, fmt.Errorf("Forgejo repository request failed with HTTP status %d", resp.StatusCode)
	}
	var r struct {
		FullName      string  `json:"full_name"`
		Description   string  `json:"description"`
		URL           string  `json:"html_url"`
		Visibility    *string `json:"visibility"`
		Private       *bool   `json:"private"`
		Internal      *bool   `json:"internal"`
		Fork          bool    `json:"fork"`
		DefaultBranch string  `json:"default_branch"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return core.Repository{}, fmt.Errorf("decode Forgejo repository response")
	}
	visibility := r.Visibility
	if visibility == nil {
		if r.Internal != nil && *r.Internal {
			value := "internal"
			visibility = &value
		} else if r.Private != nil {
			value := "public"
			if *r.Private {
				value = "private"
			}
			visibility = &value
		}
	} else {
		value := strings.ToLower(*visibility)
		visibility = &value
	}
	return core.Repository{FullName: r.FullName, Description: r.Description, URL: r.URL, Visibility: visibility, Fork: r.Fork, DefaultBranch: r.DefaultBranch}, nil
}

func (p *Forgejo) ListLabels(_ context.Context, owner, repo string) ([]core.Label, error) {
	out := make([]core.Label, 0)
	pagesRead := 0
	for page := 1; ; page++ {
		rows, response, err := p.client.ListRepoLabels(owner, repo, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: page, PageSize: 50}})
		if err != nil {
			return nil, safeError(err)
		}
		for _, r := range rows {
			out = append(out, core.Label{ID: fmt.Sprint(r.ID), Name: r.Name, Color: r.Color, Description: r.Description})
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

func (p *Forgejo) ListLabelsLimited(_ context.Context, owner, repo string, limit int) ([]core.Label, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	rows, _, err := p.client.ListRepoLabels(owner, repo, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: 1, PageSize: limit}})
	if err != nil {
		return nil, safeError(err)
	}
	out := make([]core.Label, 0, len(rows))
	for _, row := range rows {
		out = append(out, core.Label{ID: fmt.Sprint(row.ID), Name: row.Name, Color: row.Color, Description: row.Description})
	}
	return out, nil
}

func (p *Forgejo) ListScopedLabels(ctx context.Context, owner, repo, scope string) ([]core.Label, error) {
	if scope != "repo" && scope != "org" && scope != "all" {
		return nil, fmt.Errorf("invalid label scope")
	}
	out := []core.Label{}
	if scope == "repo" || scope == "all" {
		rows, err := p.ListLabels(ctx, owner, repo)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.Scope = "repository"
			out = append(out, row)
		}
	}
	if scope == "org" || scope == "all" {
		for page := 1; ; page++ {
			rows, response, err := p.client.ListOrgLabels(owner, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: page, PageSize: 50}})
			if err != nil {
				if response != nil && response.Response != nil && response.StatusCode == http.StatusNotFound {
					break
				}
				return nil, safeError(err)
			}
			for _, row := range rows {
				out = append(out, core.Label{ID: fmt.Sprint(row.ID), Name: row.Name, Color: row.Color, Description: row.Description, Scope: "organization"})
			}
			hasNext := response != nil && response.NextPage != 0
			if !hasNext {
				break
			}
			if err := checkPaginationLimit(page, true); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (p *Forgejo) ListScopedLabelsLimited(ctx context.Context, owner, repo, scope string, limit int) ([]core.Label, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	if scope != "repo" && scope != "org" && scope != "all" {
		return nil, fmt.Errorf("invalid label scope")
	}
	out := []core.Label{}
	remaining := limit
	if scope == "repo" || scope == "all" {
		rows, err := p.ListLabelsLimited(ctx, owner, repo, remaining)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.Scope = "repository"
			out = append(out, row)
		}
		remaining -= len(rows)
	}
	if (scope == "org" || scope == "all") && remaining > 0 {
		rows, response, err := p.client.ListOrgLabels(owner, forgejo.ListLabelsOptions{ListOptions: forgejo.ListOptions{Page: 1, PageSize: remaining}})
		if err != nil {
			if response != nil && response.Response != nil && response.StatusCode == http.StatusNotFound {
				return out, nil
			}
			return nil, safeError(err)
		}
		for _, row := range rows {
			if remaining == 0 {
				break
			}
			out = append(out, core.Label{ID: fmt.Sprint(row.ID), Name: row.Name, Color: row.Color, Description: row.Description, Scope: "organization"})
			remaining--
		}
	}
	return out, nil
}

func (p *Forgejo) CreateLabel(_ context.Context, owner, repo string, l core.Label) (core.Label, error) {
	r, _, err := p.client.CreateLabel(owner, repo, forgejo.CreateLabelOption{Name: l.Name, Color: l.Color, Description: l.Description})
	if err != nil {
		return core.Label{}, safeError(err)
	}
	return core.Label{ID: fmt.Sprint(r.ID), Name: r.Name, Color: r.Color, Description: r.Description}, nil
}

func (p *Forgejo) DeleteLabel(ctx context.Context, owner, repo, name string) error {
	labels, err := p.ListLabels(ctx, owner, repo)
	if err != nil {
		return err
	}
	var id string
	for _, label := range labels {
		if label.Name == name {
			if id != "" {
				return fmt.Errorf("label name is ambiguous")
			}
			id = label.ID
		}
	}
	if id == "" {
		return fmt.Errorf("label not found")
	}
	var n int64
	if _, err := fmt.Sscan(id, &n); err != nil {
		return fmt.Errorf("invalid Forgejo label id")
	}
	_, err = p.client.DeleteLabel(owner, repo, n)
	return safeError(err)
}

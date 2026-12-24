package providers

import (
	"context"
	"fmt"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

// GitHub implements the core provider contracts. Convert GitHub SDK results to core types here, keep pagination within the shared cap, sanitize failures with safeError, and verify mutations by reading them back where required. GitHub SDK calls accept contexts.
type GitHub struct {
	host, token string
	client      *gh.Client
}

func NewGitHub(host, token string) (*GitHub, error) {
	host = strings.TrimRight(host, "/")
	if host == "" {
		host = "https://api.github.com"
	}
	if err := ValidateProviderHost(host); err != nil {
		return nil, err
	}
	options := []gh.ClientOptionsFunc{}
	if token != "" {
		options = append(options, gh.WithAuthToken(token))
	}
	if host != "https://api.github.com" {
		options = append(options, gh.WithEnterpriseURLs(host+"/", host+"/"))
	}
	client, err := gh.NewClient(options...)
	if err != nil {
		return nil, err
	}
	return &GitHub{host: host, token: token, client: client}, nil
}
func (p *GitHub) ContractVersion() int { return core.ProviderContractVersion }

func (p *GitHub) Identity() core.ProviderIdentity {
	return core.ProviderIdentity{ID: core.ProviderGitHub, Host: p.host}
}

func (p *GitHub) Capabilities(context.Context) (core.CapabilitySet, error) {
	return core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true, PullMerge: true, PullClose: true, ReleaseCreate: true}, nil
}

func (p *GitHub) ValidateToken(ctx context.Context) (string, error) {
	u, _, err := p.client.Users.Get(ctx, "")
	if err != nil {
		return "", safeError(err)
	}
	return u.GetLogin(), nil
}

func (p *GitHub) GetRepository(ctx context.Context, owner, repo string) (core.Repository, error) {
	r, _, err := p.client.Repositories.Get(ctx, owner, repo)
	if err != nil {
		return core.Repository{}, safeError(err)
	}
	var visibility *string
	if r.Private != nil {
		value := "public"
		if *r.Private {
			value = "private"
		}
		visibility = &value
	}
	return core.Repository{FullName: r.GetFullName(), Description: r.GetDescription(), URL: r.GetHTMLURL(), Visibility: visibility, Fork: r.GetFork(), DefaultBranch: r.GetDefaultBranch()}, nil
}

func (p *GitHub) ListLabels(ctx context.Context, owner, repo string) ([]core.Label, error) {
	out := make([]core.Label, 0)
	pagesRead := 0
	for page := 1; ; page++ {
		rows, response, err := p.client.Issues.ListLabels(ctx, owner, repo, &gh.ListOptions{Page: page, PerPage: 100})
		if err != nil {
			return nil, safeError(err)
		}
		for _, r := range rows {
			out = append(out, core.Label{ID: r.GetNodeID(), Name: r.GetName(), Color: r.GetColor(), Description: r.GetDescription()})
		}
		pagesRead++
		if response.NextPage == 0 {
			break
		}
		if err := checkPaginationLimit(pagesRead, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *GitHub) ListLabelsLimited(ctx context.Context, owner, repo string, limit int) ([]core.Label, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	rows, _, err := p.client.Issues.ListLabels(ctx, owner, repo, &gh.ListOptions{Page: 1, PerPage: limit})
	if err != nil {
		return nil, safeError(err)
	}
	out := make([]core.Label, 0, len(rows))
	for _, row := range rows {
		out = append(out, core.Label{ID: row.GetNodeID(), Name: row.GetName(), Color: row.GetColor(), Description: row.GetDescription()})
	}
	return out, nil
}

func (p *GitHub) ListScopedLabels(ctx context.Context, owner, repo, scope string) ([]core.Label, error) {
	if scope != "repo" && scope != "org" && scope != "all" {
		return nil, fmt.Errorf("invalid label scope")
	}
	if scope == "org" {
		return []core.Label{}, nil
	}
	rows, err := p.ListLabels(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Scope = "repository"
	}
	return rows, nil
}

func (p *GitHub) ListScopedLabelsLimited(ctx context.Context, owner, repo, scope string, limit int) ([]core.Label, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	if scope != "repo" && scope != "org" && scope != "all" {
		return nil, fmt.Errorf("invalid label scope")
	}
	if scope == "org" {
		return []core.Label{}, nil
	}
	rows, err := p.ListLabelsLimited(ctx, owner, repo, limit)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Scope = "repository"
	}
	return rows, nil
}

func (p *GitHub) CreateLabel(ctx context.Context, owner, repo string, l core.Label) (core.Label, error) {
	r, _, err := p.client.Issues.CreateLabel(ctx, owner, repo, gh.CreateIssueLabelRequest{Name: l.Name, Color: &l.Color, Description: &l.Description})
	if err != nil {
		return core.Label{}, safeError(err)
	}
	return core.Label{ID: r.GetNodeID(), Name: r.GetName(), Color: r.GetColor(), Description: r.GetDescription()}, nil
}

func (p *GitHub) DeleteLabel(ctx context.Context, owner, repo, name string) error {
	_, err := p.client.Issues.DeleteLabel(ctx, owner, repo, name)
	return safeError(err)
}

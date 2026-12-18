package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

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
	return core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true}, nil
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

// ValidateProviderHost rejects ambiguous host values and cleartext remote API
// endpoints. HTTP is limited to explicit loopback development hosts.
func ValidateProviderHost(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return fmt.Errorf("provider host must be an absolute HTTP(S) URL with no credentials, path, query, or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("provider host must not include a path")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("provider host has an invalid port")
		}
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("provider host must use HTTPS")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return fmt.Errorf("HTTP provider hosts are allowed only on loopback")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
func (p *Forgejo) ContractVersion() int { return core.ProviderContractVersion }
func (p *Forgejo) Identity() core.ProviderIdentity {
	return core.ProviderIdentity{ID: core.ProviderForgejo, Host: p.host}
}
func (p *Forgejo) Capabilities(context.Context) (core.CapabilitySet, error) {
	return core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true}, nil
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

// Provider errors are normalized without echoing request objects or tokens.
func safeError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("provider request failed")
}

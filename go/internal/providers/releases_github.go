package providers

import (
	"context"
	"fmt"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

var _ core.ReleaseOperationsV1 = (*GitHub)(nil)

func (p *GitHub) CreateRelease(ctx context.Context, owner, repo string, input core.ReleaseCreateInput) (core.ProviderRelease, error) {
	release, _, err := p.client.Repositories.CreateRelease(ctx, owner, repo, gh.CreateReleaseRequest{
		TagName:    input.TagName,
		Name:       gh.Ptr(input.Title),
		Body:       gh.Ptr(input.Notes),
		Draft:      gh.Ptr(input.Draft),
		Prerelease: gh.Ptr(input.Prerelease),
	})
	if err != nil {
		return core.ProviderRelease{}, safeError(err)
	}
	if release == nil || strings.TrimSpace(release.GetHTMLURL()) == "" || release.GetTagName() != input.TagName || release.GetName() != input.Title || release.GetBody() != input.Notes || release.GetDraft() != input.Draft || release.GetPrerelease() != input.Prerelease {
		return core.ProviderRelease{}, fmt.Errorf("GitHub release creation could not be verified")
	}
	return core.ProviderRelease{TagName: release.GetTagName(), Title: release.GetName(), Notes: release.GetBody(), URL: release.GetHTMLURL(), Draft: release.GetDraft(), Prerelease: release.GetPrerelease()}, nil
}

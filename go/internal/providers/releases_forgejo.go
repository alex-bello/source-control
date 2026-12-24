package providers

import (
	"context"
	"fmt"
	"strings"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
)

var _ core.ReleaseOperationsV1 = (*Forgejo)(nil)

func (p *Forgejo) CreateRelease(_ context.Context, owner, repo string, input core.ReleaseCreateInput) (core.ProviderRelease, error) {
	release, _, err := p.client.CreateRelease(owner, repo, forgejo.CreateReleaseOption{
		TagName:      input.TagName,
		Title:        input.Title,
		Note:         input.Notes,
		IsDraft:      input.Draft,
		IsPrerelease: input.Prerelease,
	})
	if err != nil {
		return core.ProviderRelease{}, safeError(err)
	}
	if release == nil || strings.TrimSpace(release.HTMLURL) == "" || release.TagName != input.TagName || release.Title != input.Title || release.Note != input.Notes || release.IsDraft != input.Draft || release.IsPrerelease != input.Prerelease {
		return core.ProviderRelease{}, fmt.Errorf("Forgejo release creation could not be verified")
	}
	return core.ProviderRelease{TagName: release.TagName, Title: release.Title, Notes: release.Note, URL: release.HTMLURL, Draft: release.IsDraft, Prerelease: release.IsPrerelease}, nil
}

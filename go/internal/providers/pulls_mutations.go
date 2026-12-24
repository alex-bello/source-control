package providers

import (
	"context"
	"fmt"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

var _ core.PullRequestMutationsV1 = (*GitHub)(nil)
var _ core.PullRequestMutationsV1 = (*Forgejo)(nil)

func (p *GitHub) MergePullRequest(ctx context.Context, owner, repo string, number int, method core.PullRequestMergeMethod) error {
	mergeMethod := string(method)
	if _, _, err := p.client.PullRequests.Merge(ctx, owner, repo, number, "", &gh.PullRequestOptions{MergeMethod: mergeMethod}); err != nil {
		return safeError(err)
	}
	merged, _, err := p.client.PullRequests.IsMerged(ctx, owner, repo, number)
	if err != nil || !merged {
		return fmt.Errorf("GitHub pull request merge could not be verified")
	}
	return nil
}

func (p *GitHub) ClosePullRequest(ctx context.Context, owner, repo string, number int) error {
	state := "closed"
	if _, _, err := p.client.PullRequests.Edit(ctx, owner, repo, number, &gh.PullRequest{State: &state}); err != nil {
		return safeError(err)
	}
	verified, _, err := p.client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil || verified.GetState() != state {
		return fmt.Errorf("GitHub pull request close could not be verified")
	}
	return nil
}

func (p *Forgejo) MergePullRequest(ctx context.Context, owner, repo string, number int, method core.PullRequestMergeMethod) error {
	style := forgejo.MergeStyle(method)
	merged, _, err := p.client.MergePullRequest(owner, repo, int64(number), forgejo.MergePullRequestOption{Style: style})
	if err != nil || !merged {
		return safeError(fmt.Errorf("Forgejo pull request merge failed"))
	}
	verified, _, err := p.client.GetPullRequest(owner, repo, int64(number))
	if err != nil || !verified.HasMerged {
		return fmt.Errorf("Forgejo pull request merge could not be verified")
	}
	return nil
}

func (p *Forgejo) ClosePullRequest(_ context.Context, owner, repo string, number int) error {
	state := forgejo.StateClosed
	if _, _, err := p.client.EditPullRequest(owner, repo, int64(number), forgejo.EditPullRequestOption{State: &state}); err != nil {
		return safeError(err)
	}
	verified, _, err := p.client.GetPullRequest(owner, repo, int64(number))
	if err != nil || verified.State != forgejo.StateClosed {
		return fmt.Errorf("Forgejo pull request close could not be verified")
	}
	return nil
}

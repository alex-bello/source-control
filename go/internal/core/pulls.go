package core

import "context"

type PullRequest struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	State     string   `json:"state"`
	Author    string   `json:"author"`
	URL       string   `json:"url"`
	Labels    []string `json:"labels"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
	Base      string   `json:"base"`
	Head      string   `json:"head"`
	Draft     *bool    `json:"draft"`
	Mergeable *bool    `json:"mergeable"`
}

type PullRequestComment struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	URL       string `json:"url"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type PullRequestCheck struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	URL      string `json:"url"`
	Workflow string `json:"workflow,omitempty"`
}

type PullRequestInput struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Head   string   `json:"head"`
	Base   string   `json:"base"`
	Draft  bool     `json:"draft"`
	Labels []string `json:"labels"`
}

type PullRequestEdit struct {
	Title string
	Body  *string
}

type PullRequestMergeMethod string

const (
	PullRequestMerge  PullRequestMergeMethod = "merge"
	PullRequestSquash PullRequestMergeMethod = "squash"
	PullRequestRebase PullRequestMergeMethod = "rebase"
)

// PullRequestsV1 groups pull-request operations separately so providers can
// expose only the operations they actually support.
type PullRequestsV1 interface {
	ListPullRequests(context.Context, string, string, string, int) ([]PullRequest, error)
	GetPullRequest(context.Context, string, string, int) (PullRequest, error)
	EditPullRequest(context.Context, string, string, int, PullRequestEdit) (PullRequest, error)
	CreatePullRequest(context.Context, string, string, PullRequestInput) (PullRequest, error)
	ListPullRequestComments(context.Context, string, string, int) ([]PullRequestComment, error)
	CreatePullRequestComment(context.Context, string, string, int, string) (PullRequestComment, error)
	GetPullRequestDiff(context.Context, string, string, int) (string, error)
	ListPullRequestChecks(context.Context, string, string, int) ([]PullRequestCheck, error)
	MarkPullRequestReady(context.Context, string, string, int) error
}

// PullRequestMutationsV1 exposes gated operations that can merge or close a PR.
type PullRequestMutationsV1 interface {
	MergePullRequest(context.Context, string, string, int, PullRequestMergeMethod) error
	ClosePullRequest(context.Context, string, string, int) error
}

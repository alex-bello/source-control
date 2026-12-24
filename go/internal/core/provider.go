package core

import "context"

const ProviderContractVersion = 1

type ProviderID string

const (
	ProviderGitHub  ProviderID = "github"
	ProviderForgejo ProviderID = "forgejo"
)

type ProviderIdentity struct {
	ID      ProviderID `json:"id"`
	Host    string     `json:"host"`
	Account string     `json:"account,omitempty"`
}

type CapabilitySet struct {
	Repository    bool `json:"repository"`
	Auth          bool `json:"auth"`
	Labels        bool `json:"labels"`
	Issues        bool `json:"issues"`
	Pulls         bool `json:"pulls"`
	PullMerge     bool `json:"pr_merge"`
	PullClose     bool `json:"pr_close"`
	ReleaseCreate bool `json:"release_create"`
}

// ProviderV1 is the versioned seam implemented by provider adapters. This
// first slice defines identity and capabilities without provider operations.
type ProviderV1 interface {
	ContractVersion() int
	Identity() ProviderIdentity
	Capabilities(context.Context) (CapabilitySet, error)
}

type CredentialStore interface {
	Get(context.Context, string) (string, error)
	Set(context.Context, string, string) error
	Delete(context.Context, string) error
}

type Repository struct {
	FullName      string  `json:"full_name"`
	Description   string  `json:"description"`
	URL           string  `json:"url"`
	Visibility    *string `json:"visibility"`
	Fork          bool    `json:"fork"`
	DefaultBranch string  `json:"default_branch"`
}

type Label struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Scope       string `json:"scope,omitempty"`
}

type Issue struct {
	Number    int64    `json:"number"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	State     string   `json:"state"`
	Author    string   `json:"author"`
	URL       string   `json:"url"`
	Labels    []string `json:"labels"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type IssueComment struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	Author    string `json:"author"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type IssueFilter struct {
	State  string
	Limit  int
	Page   int
	Labels []string
}

type IssueInput struct {
	Title    string
	Body     string
	Labels   []string
	HasTitle bool
	HasBody  bool
}

type IssueOperationsV1 interface {
	ListIssues(context.Context, string, string, IssueFilter) ([]Issue, error)
	GetIssue(context.Context, string, string, int64) (Issue, error)
	CreateIssue(context.Context, string, string, IssueInput) (Issue, error)
	EditIssue(context.Context, string, string, int64, IssueInput) (Issue, error)
	SetIssueState(context.Context, string, string, int64, string) (Issue, error)
	ListIssueComments(context.Context, string, string, int64, IssueFilter) ([]IssueComment, error)
	CreateIssueComment(context.Context, string, string, int64, string) (IssueComment, error)
	AddIssueLabel(context.Context, string, string, int64, string) error
	RemoveIssueLabel(context.Context, string, string, int64, string) error
}

// OperationsV1 is implemented by each registered provider adapter.
type OperationsV1 interface {
	ProviderV1
	ValidateToken(context.Context) (string, error)
	GetRepository(context.Context, string, string) (Repository, error)
	ListLabels(context.Context, string, string) ([]Label, error)
	ListScopedLabels(context.Context, string, string, string) ([]Label, error)
	CreateLabel(context.Context, string, string, Label) (Label, error)
	DeleteLabel(context.Context, string, string, string) error
}

// BoundedLabelLister exposes user-facing pagination without weakening the
// complete ListLabels inventory used by mutation safety checks.
type BoundedLabelLister interface {
	ListLabelsLimited(context.Context, string, string, int) ([]Label, error)
}

// BoundedScopedLabelLister exposes result-limited scoped lists without
// weakening the complete ListScopedLabels inventory used by mutation checks.
type BoundedScopedLabelLister interface {
	ListScopedLabelsLimited(context.Context, string, string, string, int) ([]Label, error)
}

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
	Repository bool `json:"repository"`
	Auth       bool `json:"auth"`
	Labels     bool `json:"labels"`
	Issues     bool `json:"issues"`
	Pulls      bool `json:"pulls"`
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
	FullName string `json:"full_name"`
	URL      string `json:"url"`
	Private  bool   `json:"private"`
}

type Label struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

// OperationsV1 is implemented by each registered provider adapter.
type OperationsV1 interface {
	ProviderV1
	ValidateToken(context.Context) (string, error)
	GetRepository(context.Context, string, string) (Repository, error)
	ListLabels(context.Context, string, string) ([]Label, error)
	CreateLabel(context.Context, string, string, Label) (Label, error)
	DeleteLabel(context.Context, string, string, string) error
}

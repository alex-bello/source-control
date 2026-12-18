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

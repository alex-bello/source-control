package core

import "context"

// ReleaseCreateInput contains the fields needed to create a provider release.
type ReleaseCreateInput struct {
	TagName    string
	Title      string
	Notes      string
	Draft      bool
	Prerelease bool
}

// ProviderRelease is the normalized state returned after creating a release.
type ProviderRelease struct {
	TagName    string `json:"tag_name"`
	Title      string `json:"title"`
	Notes      string `json:"notes"`
	URL        string `json:"url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// ReleaseOperationsV1 groups provider release operations separately so
// providers can expose only operations they support.
type ReleaseOperationsV1 interface {
	CreateRelease(context.Context, string, string, ReleaseCreateInput) (ProviderRelease, error)
}

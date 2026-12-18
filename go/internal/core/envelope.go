package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

type Envelope struct {
	Provider   ProviderID     `json:"provider"`
	Operation  string         `json:"operation"`
	Repository string         `json:"repository"`
	Data       map[string]any `json:"data"`
}

func NewEnvelope(provider ProviderID, operation, repository string, data map[string]any) (Envelope, error) {
	e := Envelope{Provider: provider, Operation: operation, Repository: repository, Data: data}
	if err := e.Validate(); err != nil {
		return Envelope{}, err
	}
	return e, nil
}

func (e Envelope) Validate() error {
	if e.Provider != ProviderGitHub && e.Provider != ProviderForgejo {
		return NewError(ErrorNormalize, "invalid provider identity")
	}
	if strings.TrimSpace(e.Operation) == "" {
		return NewError(ErrorNormalize, "operation is required")
	}
	if !validRepositoryIdentity(e.Repository) {
		return NewError(ErrorNormalize, "repository must be OWNER/NAME")
	}
	if e.Data == nil {
		return NewError(ErrorNormalize, "data is required")
	}
	if _, err := json.Marshal(e.Data); err != nil {
		return NewError(ErrorNormalize, "data cannot be encoded: %v", err)
	}
	return nil
}

func validRepositoryIdentity(repository string) bool {
	parts := strings.Split(repository, "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || part != strings.TrimSpace(part) ||
			strings.IndexFunc(part, unicode.IsSpace) >= 0 {
			return false
		}
	}
	return true
}

func (e Envelope) MarshalJSON() ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	type wire Envelope
	return json.Marshal(wire(e))
}

func (e Envelope) String() string {
	b, err := json.Marshal(e)
	if err != nil {
		return fmt.Sprintf("<invalid envelope: %v>", err)
	}
	return string(b)
}

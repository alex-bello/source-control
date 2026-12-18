package providers

import (
	"context"
	"fmt"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/zalando/go-keyring"
)

const keyringService = "source-control"

type KeyringStore struct{}

func (KeyringStore) Get(_ context.Context, key string) (string, error) {
	v, e := keyring.Get(keyringService, key)
	if e == keyring.ErrNotFound {
		return "", nil
	}
	if e != nil {
		return "", fmt.Errorf("credential store unavailable")
	}
	return v, nil
}
func (KeyringStore) Set(_ context.Context, key, value string) error {
	if err := keyring.Set(keyringService, key, value); err != nil {
		return fmt.Errorf("credential store unavailable")
	}
	return nil
}
func (KeyringStore) Delete(_ context.Context, key string) error {
	if err := keyring.Delete(keyringService, key); err != nil && err != keyring.ErrNotFound {
		return fmt.Errorf("credential store unavailable")
	}
	return nil
}

func CredentialKey(id core.ProviderID, host string) string { return string(id) + "@" + host }

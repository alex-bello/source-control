package providers

import (
	"context"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeyringStoreRoundTrip(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	store := KeyringStore{}
	ctx := context.Background()
	if got, err := store.Get(ctx, CredentialKey("github", "https://github.com")); err != nil || got != "" {
		t.Fatalf("initial Get = %q, %v", got, err)
	}
	if err := store.Set(ctx, CredentialKey("github", "https://github.com"), "secret"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, CredentialKey("github", "https://github.com")); err != nil || got != "secret" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := store.Delete(ctx, CredentialKey("github", "https://github.com")); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, CredentialKey("github", "https://github.com")); err != nil || got != "" {
		t.Fatalf("Get after Delete = %q, %v", got, err)
	}
}

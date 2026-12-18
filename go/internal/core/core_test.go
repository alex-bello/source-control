package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeProvider struct{}

func (fakeProvider) ContractVersion() int { return ProviderContractVersion }
func (fakeProvider) Identity() ProviderIdentity {
	return ProviderIdentity{ID: ProviderForgejo, Host: "git.example.test"}
}
func (fakeProvider) Capabilities(context.Context) (CapabilitySet, error) {
	return CapabilitySet{Repository: true}, nil
}

type fakeCredentialStore map[string]string

func (s fakeCredentialStore) Get(_ context.Context, host string) (string, error) {
	v, ok := s[host]
	if !ok {
		return "", errors.New("credential missing")
	}
	return v, nil
}
func (s fakeCredentialStore) Set(_ context.Context, host, value string) error {
	s[host] = value
	return nil
}
func (s fakeCredentialStore) Delete(_ context.Context, host string) error {
	delete(s, host)
	return nil
}

func TestProviderAndCredentialSeamsAreInjectable(t *testing.T) {
	var provider ProviderV1 = fakeProvider{}
	if provider.ContractVersion() != 1 || provider.Identity().ID != ProviderForgejo {
		t.Fatalf("unexpected provider contract: %#v", provider.Identity())
	}
	caps, err := provider.Capabilities(context.Background())
	if err != nil || !caps.Repository {
		t.Fatalf("capabilities = %#v, %v", caps, err)
	}
	var store CredentialStore = fakeCredentialStore{}
	if err := store.Set(context.Background(), "git.example.test", "token"); err != nil {
		t.Fatal(err)
	}
	if token, err := store.Get(context.Background(), "git.example.test"); err != nil || token != "token" {
		t.Fatalf("Get() = %q, %v", token, err)
	}
}

func TestEnvelopeRejectsUnknownOrInvalidOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    ProviderID
		op   string
		repo string
		data map[string]any
	}{
		{name: "unknown provider", p: "other", op: "repo.view", repo: "owner/name", data: map[string]any{}},
		{name: "missing operation", p: ProviderForgejo, repo: "owner/name", data: map[string]any{}},
		{name: "invalid repository without slash", p: ProviderGitHub, op: "repo.view", repo: "owner", data: map[string]any{}},
		{name: "repository without owner", p: ProviderGitHub, op: "repo.view", repo: "/name", data: map[string]any{}},
		{name: "repository without name", p: ProviderGitHub, op: "repo.view", repo: "owner/", data: map[string]any{}},
		{name: "repository with empty owner and name", p: ProviderGitHub, op: "repo.view", repo: "/", data: map[string]any{}},
		{name: "repository with extra path segment", p: ProviderGitHub, op: "repo.view", repo: "owner/name/extra", data: map[string]any{}},
		{name: "repository with surrounding whitespace", p: ProviderGitHub, op: "repo.view", repo: " owner/name ", data: map[string]any{}},
		{name: "repository with internal whitespace", p: ProviderGitHub, op: "repo.view", repo: "owner/name space", data: map[string]any{}},
		{name: "missing data", p: ProviderGitHub, op: "repo.view", repo: "owner/name"},
		{name: "unencodable data", p: ProviderGitHub, op: "repo.view", repo: "owner/name", data: map[string]any{"bad": make(chan int)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewEnvelope(tc.p, tc.op, tc.repo, tc.data); err == nil {
				t.Fatal("expected invalid result to be rejected")
			}
		})
	}
	if _, err := NewEnvelope(ProviderForgejo, "repo.view", "owner/name", map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(Envelope{Provider: "unknown", Operation: "repo.view", Repository: "owner/name", Data: map[string]any{}}); err == nil {
		t.Fatal("MarshalJSON accepted an invalid envelope")
	}
}

func TestErrorExitCodesMatchSharedContract(t *testing.T) {
	cases := []struct {
		kind ErrorKind
		want int
	}{
		{ErrorUsage, ExitUsage}, {ErrorDetection, ExitDetection}, {ErrorUnsupported, ExitUnsupported},
		{ErrorMissing, ExitMissing}, {ErrorAuthentication, ExitAuthentication}, {ErrorNative, ExitNative},
		{ErrorNormalize, ExitNormalize}, {ErrorVersion, ExitVersion},
	}
	for _, tc := range cases {
		if got := ExitCodeForKind(tc.kind); got != tc.want {
			t.Fatalf("ExitCodeForKind(%s) = %d, want %d", tc.kind, got, tc.want)
		}
	}
	if got := ExitCodeForKind("unknown"); got != ExitNative {
		t.Fatalf("unknown error kind exit = %d, want %d", got, ExitNative)
	}
}

func TestRedactText(t *testing.T) {
	got := RedactText("Authorization: Bearer secret-token ghp_1234567890 github_pat_1234567890abcdef https://alice:pw@forgejo.test/repo?token=private&auth=another-secret")
	for _, secret := range []string{"secret-token", "ghp_1234567890", "github_pat_1234567890abcdef", "alice:pw", "private", "another-secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q remains in %q", secret, got)
		}
	}
}

func TestRedactorMasksKnownSecretsLongestFirst(t *testing.T) {
	redactor := NewRedactor()
	redactor.AddSecrets("secret-value", "prefix-secret-value", "secret-value")

	got := redactor.Redact("prefix-secret-value secret-value")
	if got != "[redacted] [redacted]" {
		t.Fatalf("Redact() = %q, want exact known values masked", got)
	}
}

func TestRedactorRegistersSensitiveEnvironmentValues(t *testing.T) {
	secret := "known-environment-token-value"
	authSecret := "known-authentication-secret"
	redactor := NewRedactorFromEnvironment([]string{
		"SC_API_TOKEN=" + secret,
		"PRIVATE_KEY=" + authSecret,
		"TOKENIZERS_PARALLELISM=false",
		"SSH_AUTH_SOCK=/tmp/agent.sock",
		"SC_AUTH_REFRESH=1",
	})

	got := redactor.Redact(secret + " " + authSecret + " false /tmp/agent.sock 1")
	if strings.Contains(got, secret) || strings.Contains(got, authSecret) {
		t.Fatalf("sensitive environment values remain in %q", got)
	}
	for _, ordinary := range []string{"false", "/tmp/agent.sock", "1"} {
		if !strings.Contains(got, ordinary) {
			t.Fatalf("ordinary environment value %q was changed in %q", ordinary, got)
		}
	}
}

func TestErrorStringRedactsMessagesAndCauses(t *testing.T) {
	for _, err := range []error{
		&Error{Kind: ErrorNative, Message: "request failed: Bearer secret-token"},
		&Error{Kind: ErrorNative, Cause: errors.New("request failed: https://alice:pw@forgejo.test")},
	} {
		got := err.Error()
		if strings.Contains(got, "secret-token") || strings.Contains(got, "alice:pw") {
			t.Fatalf("error leaked credentials: %q", got)
		}
	}
}

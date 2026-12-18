package providers

import "testing"

func TestValidateProviderHost(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantErr bool
	}{
		{name: "public HTTPS", host: "https://api.github.com"},
		{name: "enterprise HTTPS with port", host: "https://forgejo.example:8443"},
		{name: "localhost development HTTP", host: "http://localhost:3000"},
		{name: "loopback IPv4 development HTTP", host: "http://127.0.0.1:3000"},
		{name: "loopback IPv6 development HTTP", host: "http://[::1]:3000"},
		{name: "localhost subdomain development HTTP", host: "http://api.localhost:3000"},
		{name: "remote HTTP", host: "http://forgejo.example", wantErr: true},
		{name: "file scheme", host: "file:///tmp/provider", wantErr: true},
		{name: "missing scheme", host: "forgejo.example", wantErr: true},
		{name: "credentials", host: "https://user:password@forgejo.example", wantErr: true},
		{name: "path", host: "https://forgejo.example/forgejo", wantErr: true},
		{name: "query", host: "https://forgejo.example?token=secret", wantErr: true},
		{name: "fragment", host: "https://forgejo.example#api", wantErr: true},
		{name: "invalid port", host: "https://forgejo.example:70000", wantErr: true},
		{name: "empty", host: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateProviderHost(tt.host)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateProviderHost(%q) error = %v; wantErr %v", tt.host, err, tt.wantErr)
			}
		})
	}
}

func TestNewGitHubAllowsOnlyLoopbackHTTPForDevelopment(t *testing.T) {
	if _, err := NewGitHub("http://localhost:3000", "token"); err != nil {
		t.Fatalf("loopback constructor: %v", err)
	}
	if _, err := NewGitHub("http://github.example", "token"); err == nil {
		t.Fatal("expected remote HTTP host to be rejected")
	}
}

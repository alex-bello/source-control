package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestCreateReleaseForBothProviders(t *testing.T) {
	for _, provider := range []string{"github", "forgejo"} {
		t.Run(provider, func(t *testing.T) {
			requestSeen := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if provider == "github" {
					if r.Method != http.MethodPost || r.URL.Path != "/api/v3/repos/acme/widget/releases" {
						http.NotFound(w, r)
						return
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode request body: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					requestSeen = body["tag_name"] == "v1.2.3" && body["name"] == "Stable" && body["body"] == "Release notes" && body["draft"] == true && body["prerelease"] == true
					_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","name":"Stable","body":"Release notes","draft":true,"prerelease":true,"html_url":"https://github.test/acme/widget/releases/tag/v1.2.3"}`))
					return
				}
				if r.Method == http.MethodGet && r.URL.Path == "/api/v1/version" {
					_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/acme/widget/releases" {
					http.NotFound(w, r)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request body: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				requestSeen = body["tag_name"] == "v1.2.3" && body["name"] == "Stable" && body["body"] == "Release notes" && body["draft"] == true && body["prerelease"] == true
				_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","name":"Stable","body":"Release notes","draft":true,"prerelease":true,"html_url":"https://forgejo.test/acme/widget/releases/tag/v1.2.3"}`))
			}))
			defer server.Close()

			var operations core.ReleaseOperationsV1
			if provider == "github" {
				p, err := NewGitHub(server.URL, "token")
				if err != nil {
					t.Fatal(err)
				}
				operations = p
			} else {
				p, err := NewForgejo(server.URL, "token")
				if err != nil {
					t.Fatal(err)
				}
				operations = p
			}
			got, err := operations.CreateRelease(context.Background(), "acme", "widget", core.ReleaseCreateInput{TagName: "v1.2.3", Title: "Stable", Notes: "Release notes", Draft: true, Prerelease: true})
			if err != nil {
				t.Fatalf("CreateRelease: %v", err)
			}
			if !requestSeen {
				t.Fatal("provider request did not include all release fields")
			}
			wantURL := "https://" + provider + ".test/acme/widget/releases/tag/v1.2.3"
			if got.TagName != "v1.2.3" || got.Title != "Stable" || got.Notes != "Release notes" || got.URL != wantURL || !got.Draft || !got.Prerelease {
				t.Fatalf("normalized result = %#v", got)
			}
		})
	}
}

func TestCreateReleaseRejectsProviderFailureAndUnverifiedResult(t *testing.T) {
	for _, providerKind := range []string{"github", "forgejo"} {
		for _, tc := range []struct {
			name   string
			status int
			body   string
		}{
			{name: "provider failure", status: http.StatusInternalServerError, body: `{}`},
			{name: "unverified result", status: http.StatusCreated, body: `{"tag_name":"v1.2.3","name":"wrong","body":"notes","html_url":"https://provider.test/release"}`},
		} {
			t.Run(providerKind+"/"+tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if providerKind == "forgejo" && r.Method == http.MethodGet && r.URL.Path == "/api/v1/version" {
						_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
						return
					}
					wantPath := "/api/v3/repos/acme/widget/releases"
					if providerKind == "forgejo" {
						wantPath = "/api/v1/repos/acme/widget/releases"
					}
					if r.URL.Path != wantPath {
						http.NotFound(w, r)
						return
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer server.Close()
				var operations core.ReleaseOperationsV1
				if providerKind == "github" {
					provider, err := NewGitHub(server.URL, "token")
					if err != nil {
						t.Fatal(err)
					}
					operations = provider
				} else {
					provider, err := NewForgejo(server.URL, "token")
					if err != nil {
						t.Fatal(err)
					}
					operations = provider
				}
				if got, err := operations.CreateRelease(context.Background(), "acme", "widget", core.ReleaseCreateInput{TagName: "v1.2.3", Title: "Stable", Notes: "notes"}); err == nil || got.URL != "" {
					t.Fatalf("CreateRelease = %#v, %v; want safe failure and no result", got, err)
				}
			})
		}
	}
}

package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestBoundedLabelListsRequestOnlyTheRequestedPage(t *testing.T) {
	for _, provider := range []string{"github", "forgejo"} {
		t.Run(provider, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/version") {
					_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
					return
				}
				requests++
				pageSize := r.URL.Query().Get("limit")
				if provider == "github" {
					pageSize = r.URL.Query().Get("per_page")
				}
				if r.URL.Query().Get("page") != "1" || pageSize != "2" {
					t.Errorf("unexpected query %s", r.URL.RawQuery)
				}
				w.Header().Set("Link", `<`+serverURL(r)+r.URL.Path+`?page=2>; rel="next"`)
				_, _ = w.Write([]byte(`[ {"id":1,"name":"a"}, {"id":2,"name":"b"} ]`))
			}))
			defer server.Close()
			var rows []core.Label
			var err error
			if provider == "github" {
				p, e := NewGitHub(server.URL, "token")
				if e != nil {
					t.Fatal(e)
				}
				rows, err = p.ListScopedLabelsLimited(context.Background(), "o", "r", "all", 2)
			} else {
				p, e := NewForgejo(server.URL, "token")
				if e != nil {
					t.Fatal(e)
				}
				rows, err = p.ListScopedLabelsLimited(context.Background(), "o", "r", "all", 2)
			}
			if err != nil || len(rows) != 2 || requests != 1 {
				t.Fatalf("rows=%v requests=%d err=%v", rows, requests, err)
			}
		})
	}
}

func TestGitHubProviderV1Operations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("authorization header missing")
		}
		switch r.URL.Path {
		case "/api/v3/user":
			_, _ = w.Write([]byte(`{"login":"alice"}`))
		case "/api/v3/repos/acme/widget":
			_, _ = w.Write([]byte(`{"full_name":"acme/widget","html_url":"https://github.test/acme/widget","private":true}`))
		case "/api/v3/repos/acme/widget/labels":
			if r.Method == http.MethodPost {
				var input map[string]any
				_ = json.NewDecoder(r.Body).Decode(&input)
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "node_id": "label-1", "name": input["name"], "color": input["color"], "description": input["description"]})
				return
			}
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`[{"id":2,"node_id":"label-2","name":"feature","color":"00ff00","description":"feature"}]`))
				return
			}
			w.Header().Set("Link", "<"+serverURL(r)+"/api/v3/repos/acme/widget/labels?page=2>; rel=\"next\"")
			_, _ = w.Write([]byte(`[{"id":1,"node_id":"label-1","name":"bug","color":"ff0000","description":"defect"}]`))
		case "/api/v3/repos/acme/widget/labels/bug":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	assertProviderContract(t, p)
	if user, err := p.ValidateToken(context.Background()); err != nil || user != "alice" {
		t.Fatalf("ValidateToken = %q, %v", user, err)
	}
	repo, err := p.GetRepository(context.Background(), "acme", "widget")
	if err != nil || repo.FullName != "acme/widget" || repo.Visibility == nil || *repo.Visibility != "private" {
		t.Fatalf("GetRepository = %#v, %v", repo, err)
	}
	labels, err := p.ListLabels(context.Background(), "acme", "widget")
	if err != nil || len(labels) != 2 || labels[0].Name != "bug" || labels[1].Name != "feature" {
		t.Fatalf("ListLabels = %#v, %v", labels, err)
	}
	label, err := p.CreateLabel(context.Background(), "acme", "widget", core.Label{Name: "feature", Color: "00ff00"})
	if err != nil || label.Name != "feature" {
		t.Fatalf("CreateLabel = %#v, %v", label, err)
	}
	if err := p.DeleteLabel(context.Background(), "acme", "widget", "bug"); err != nil {
		t.Fatal(err)
	}
}

func TestForgejoProviderV1Operations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token test-token" {
			t.Errorf("authorization header missing: %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v1/user":
			_, _ = w.Write([]byte(`{"login":"alice","username":"alice"}`))
		case "/api/v1/repos/acme/widget":
			_, _ = w.Write([]byte(`{"full_name":"acme/widget","html_url":"https://forgejo.test/acme/widget","private":true}`))
		case "/api/v1/repos/acme/widget/labels":
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"id":2,"name":"feature","color":"00ff00"}`))
				return
			}
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`[{"id":3,"name":"feature","color":"00ff00","description":"feature"}]`))
				return
			}
			w.Header().Set("Link", "<"+serverURL(r)+"/api/v1/repos/acme/widget/labels?page=2>; rel=\"next\"")
			_, _ = w.Write([]byte(`[{"id":2,"name":"bug","color":"ff0000","description":"defect"}]`))
		case "/api/v1/repos/acme/widget/labels/2":
			w.WriteHeader(http.StatusNoContent)
		case "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	assertProviderContract(t, p)
	if user, err := p.ValidateToken(context.Background()); err != nil || user != "alice" {
		t.Fatalf("ValidateToken = %q, %v", user, err)
	}
	repo, err := p.GetRepository(context.Background(), "acme", "widget")
	if err != nil || repo.FullName != "acme/widget" || repo.Visibility == nil || *repo.Visibility != "private" {
		t.Fatalf("GetRepository = %#v, %v", repo, err)
	}
	labels, err := p.ListLabels(context.Background(), "acme", "widget")
	if err != nil || len(labels) != 2 || labels[0].Name != "bug" || labels[1].Name != "feature" {
		t.Fatalf("ListLabels = %#v, %v", labels, err)
	}
	label, err := p.CreateLabel(context.Background(), "acme", "widget", core.Label{Name: "feature", Color: "00ff00"})
	if err != nil || label.Name != "feature" {
		t.Fatalf("CreateLabel = %#v, %v", label, err)
	}
	if err := p.DeleteLabel(context.Background(), "acme", "widget", "bug"); err != nil {
		t.Fatal(err)
	}
}

func serverURL(r *http.Request) string { return "http://" + r.Host }

func TestLabelListNormalizesMalformedResponsesAndAPIErrors(t *testing.T) {
	for _, provider := range []string{"github", "forgejo"} {
		for _, response := range []struct {
			name   string
			status int
			body   string
		}{{"malformed", http.StatusOK, "not-json"}, {"api-error", http.StatusInternalServerError, "credential leak sentinel"}} {
			t.Run(provider+"/"+response.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/api/v1/version" {
						_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
						return
					}
					if strings.HasSuffix(r.URL.Path, "/labels") {
						w.WriteHeader(response.status)
						_, _ = w.Write([]byte(response.body))
						return
					}
					http.NotFound(w, r)
				}))
				defer server.Close()
				var p core.OperationsV1
				var err error
				if provider == "github" {
					p, err = NewGitHub(server.URL, "test-token")
				} else {
					p, err = NewForgejo(server.URL, "test-token")
				}
				if err != nil {
					t.Fatal(err)
				}
				_, err = p.ListLabels(context.Background(), "acme", "widget")
				if err == nil {
					t.Fatal("expected provider response failure")
				}
				if strings.Contains(err.Error(), "credential leak sentinel") {
					t.Fatalf("provider error leaked response body: %v", err)
				}
			})
		}
	}
}

func assertProviderContract(t *testing.T, p core.OperationsV1) {
	t.Helper()
	if p.ContractVersion() != core.ProviderContractVersion {
		t.Fatalf("contract version = %d", p.ContractVersion())
	}
	caps, err := p.Capabilities(context.Background())
	if err != nil || !caps.Repository || !caps.Auth || !caps.Labels {
		t.Fatalf("Capabilities = %#v, %v", caps, err)
	}
}

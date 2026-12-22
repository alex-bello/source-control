package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestForgejoScopedLabelsAndAmbiguousMutationPreflight(t *testing.T) {
	var writes int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"1.21.0"}`))
		case strings.HasSuffix(r.URL.Path, "/orgs/o/labels"):
			_, _ = w.Write([]byte(`[{"id":2,"name":"bug","color":"ff0000"}]`))
		case strings.HasSuffix(r.URL.Path, "/repos/o/r/labels") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":1,"name":"bug","color":"00ff00"}]`))
		case r.Method != http.MethodGet:
			writes++
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := p.ListScopedLabels(context.Background(), "o", "r", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 || labels[0].Scope != "repository" || labels[1].Scope != "organization" {
		t.Fatalf("unexpected scoped labels: %#v", labels)
	}
	if err := p.AddIssueLabel(context.Background(), "o", "r", 1, "bug"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous add returned %v", err)
	}
	if _, err := p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "new", Labels: []string{"bug"}}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous create returned %v", err)
	}
	if writes != 0 {
		t.Fatalf("ambiguous preflight made %d provider writes", writes)
	}
}

func TestGitHubCreateIssueReadsBackRequestedLabels(t *testing.T) {
	var readbacks int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/labels"):
			_, _ = w.Write([]byte(`[{"id":4,"node_id":"LA_bug","name":"bug"}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues"):
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues/3"):
			readbacks++
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[{"id":4,"node_id":"LA_bug","name":"bug"}]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	issue, err := p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "new", Labels: []string{"bug"}})
	if err != nil {
		t.Fatal(err)
	}
	if readbacks != 1 || len(issue.Labels) != 1 || issue.Labels[0] != "bug" {
		t.Fatalf("issue=%#v readbacks=%d", issue, readbacks)
	}
}

func TestGitHubCreateIssueRejectsLabelsMissingFromReadBack(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/labels"):
			_, _ = w.Write([]byte(`[{"id":4,"node_id":"LA_bug","name":"bug"}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues"):
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[{"id":4,"node_id":"LA_bug","name":"bug"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues/3"):
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "new", Labels: []string{"bug"}}); err == nil || !strings.Contains(err.Error(), "could not be verified") {
		t.Fatalf("create returned %v", err)
	}
}

func TestGitHubScopedOrganizationLabelsAreEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected provider request for GitHub organization scope: %s", r.URL.Path)
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := p.ListScopedLabels(context.Background(), "o", "r", "org")
	if err != nil || len(labels) != 0 {
		t.Fatalf("labels=%#v err=%v", labels, err)
	}
}

func TestForgejoOrganizationListOnlyTreatsActualNotFoundAsEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"1.21.0"}`))
		case strings.HasSuffix(r.URL.Path, "/repos/o/r/labels"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/orgs/o/labels"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"not found upstream"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ListScopedLabels(context.Background(), "o", "r", "all"); err == nil {
		t.Fatal("HTTP 500 was treated as an empty organization label list")
	}
}

func TestForgejoAllIssueLabelsFollowsPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"1.21.0"}`))
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"id":2,"name":"second"}]`))
			return
		}
		w.Header().Set("Link", `<`+"http://"+r.Host+r.URL.Path+`?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"id":1,"name":"first"}]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	labels, err := p.allForgejoIssueLabels("o", "r", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 || labels[0].ID != 1 || labels[1].ID != 2 {
		t.Fatalf("unexpected labels: %#v", labels)
	}
}

func TestForgejoCreateIssueRejectsLabelsMissingFromReadBack(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"1.21.0"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/labels"):
			_, _ = w.Write([]byte(`[{"id":4,"name":"bug"}]`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/orgs/o/labels"):
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues"):
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[{"id":4,"name":"bug"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/o/r/issues/3"):
			_, _ = w.Write([]byte(`{"number":3,"title":"new","html_url":"https://example/issues/3","labels":[]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "new", Labels: []string{"bug"}}); err == nil || !strings.Contains(err.Error(), "could not be verified") {
		t.Fatalf("create returned %v", err)
	}
}

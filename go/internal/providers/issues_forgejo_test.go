package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	gh "github.com/google/go-github/v93/github"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestForgejoIssueNormalizedFieldsMatchSharedContract(t *testing.T) {
	forgejoResult := forgejoIssue(&forgejo.Issue{Index: 7, Title: "title", Body: "body", State: forgejo.StateOpen, HTMLURL: "https://host/o/r/issues/7", Poster: &forgejo.User{UserName: "alice"}, Labels: []*forgejo.Label{{Name: "bug"}}})
	githubResult := ghIssue(&gh.Issue{Number: gh.Int(7), Title: gh.String("title"), Body: gh.String("body"), State: gh.String("open"), HTMLURL: gh.String("https://host/o/r/issues/7"), User: &gh.User{Login: gh.String("alice")}, Labels: []*gh.Label{{Name: "bug"}}})
	if !reflect.DeepEqual(forgejoResult, githubResult) {
		t.Fatalf("provider normalized output differs:\nforgejo=%#v\ngithub=%#v", forgejoResult, githubResult)
	}
	if forgejoResult.Number != 7 || forgejoResult.Author != "alice" || len(forgejoResult.Labels) != 1 || forgejoResult.Labels[0] != "bug" {
		t.Fatalf("normalized fields missing: %#v", forgejoResult)
	}
	b, err := json.Marshal(forgejoResult)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"createdAt"`, `"updatedAt"`, `"labels":["bug"]`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("normalized JSON %s missing %s", b, key)
		}
	}
}

func TestForgejoIssueListFollowsPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"number":2,"title":"second","state":"open"}]`))
			return
		}
		w.Header().Set("Link", `<http://`+r.Host+`/api/v1/repos/o/r/issues?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"number":1,"title":"first","state":"open"}]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.ListIssues(context.Background(), "o", "r", core.IssueFilter{State: "open", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[1].Number != 2 {
		t.Fatalf("pagination result: %#v", items)
	}
}

func TestForgejoIssueLabelFilterPaginatesBeforeLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
			return
		}
		requests++
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"number":2,"title":"wanted","state":"open","labels":[{"name":"wanted"}]}]`))
			return
		}
		w.Header().Set("Link", `<http://`+r.Host+`/api/v1/repos/o/r/issues?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"number":1,"title":"other","state":"open","labels":[{"name":"other"}]}]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.ListIssues(context.Background(), "o", "r", core.IssueFilter{State: "open", Limit: 1, Labels: []string{"wanted"}})
	if err != nil || len(items) != 1 || items[0].Number != 2 || requests != 2 {
		t.Fatalf("items=%#v requests=%d err=%v", items, requests, err)
	}
}

func TestForgejoIssuePaginationStopsAtPageLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/version") {
			_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
			return
		}
		requests++
		w.Header().Set("Link", `<http://`+r.Host+`/api/v1/repos/o/r/issues?page=1>; rel="next"`)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ListIssues(context.Background(), "o", "r", core.IssueFilter{State: "open", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "maximum of 100 pages") {
		t.Fatalf("expected pagination limit error, got %v", err)
	}
	if requests != maxPaginationPages {
		t.Fatalf("made %d requests, want %d", requests, maxPaginationPages)
	}
}

func TestForgejoIssueAuthMalformedAndWriteVerification(t *testing.T) {
	mode := "auth"
	labelPresent := false
	calls := map[string]int{}
	createCalls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.Method+" "+r.URL.Path]++
		if strings.HasSuffix(r.URL.Path, "/version") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/issues") && r.Method == http.MethodPost {
			createCalls++
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if mode == "auth" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"private token detail"}`))
			return
		}
		if mode == "malformed" {
			_, _ = w.Write([]byte("not-json"))
			return
		}
		if strings.Contains(r.URL.Path, "/orgs/") && strings.HasSuffix(r.URL.Path, "/labels") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/labels") {
			if r.Method == http.MethodGet {
				if !strings.Contains(r.URL.Path, "/issues/") || labelPresent {
					_, _ = w.Write([]byte(`[{"id":4,"name":"bug"}]`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
				return
			}
			if r.Method == http.MethodPost {
				labelPresent = true
				_, _ = w.Write([]byte(`[{"id":4,"name":"bug"}]`))
				return
			}
		}
		if strings.HasSuffix(r.URL.Path, "/labels/4") && r.Method == http.MethodDelete {
			labelPresent = false
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer s.Close()
	p, err := NewForgejo(s.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.GetIssue(context.Background(), "o", "r", 1); err == nil || strings.Contains(err.Error(), "private token detail") {
		t.Fatalf("auth error not safely normalized: %v", err)
	}
	mode = "malformed"
	if _, err = p.GetIssue(context.Background(), "o", "r", 1); err == nil {
		t.Fatal("malformed provider response accepted")
	}
	mode = "ok"
	if err = p.AddIssueLabel(context.Background(), "o", "r", 1, "bug"); err != nil {
		t.Fatalf("add label: %v", err)
	}
	if err = p.RemoveIssueLabel(context.Background(), "o", "r", 1, "4"); err != nil {
		t.Fatalf("remove label: %v", err)
	}
	if labelPresent {
		t.Fatal("label remained after verified removal")
	}
	_, _ = p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "x", Body: "y"})
	if createCalls != 1 {
		t.Fatalf("ambiguous failed write attempted %d times, want one", createCalls)
	}
}

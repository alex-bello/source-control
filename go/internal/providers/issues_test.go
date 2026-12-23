package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestGitHubListIssuesFollowsPaginationAndFiltersPullRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v3/repos/o/r/issues") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[ {"number":2,"title":"second","state":"open","html_url":"https://example/issues/2"} ]`))
			return
		}
		w.Header().Set("Link", `<`+issueServerURL(r)+`/api/v3/repos/o/r/issues?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[ {"number":1,"title":"first","state":"open","html_url":"https://example/issues/1"}, {"number":9,"title":"PR","state":"open","pull_request":{"url":"https://example/pulls/9"}} ]`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.ListIssues(context.Background(), "o", "r", core.IssueFilter{State: "open", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Number != 1 || items[1].Number != 2 {
		t.Fatalf("unexpected items: %#v", items)
	}
}

func TestGitHubIssueAnyLabelFilterPaginatesBeforeLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"number":2,"title":"other","state":"open","labels":[{"name":"other"}]}]`))
			return
		}
		w.Header().Set("Link", `<`+issueServerURL(r)+`/api/v3/repos/o/r/issues?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"number":1,"title":"skip","state":"open","labels":[{"name":"skip"}]}]`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.ListIssues(context.Background(), "o", "r", core.IssueFilter{State: "open", Limit: 1, Labels: []string{"wanted", "other"}})
	if err != nil || len(items) != 1 || items[0].Number != 2 || requests != 2 {
		t.Fatalf("any-label semantics: items=%#v requests=%d err=%v", items, requests, err)
	}
}

func TestGitHubIssuePaginationStopsAtPageLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Link", `<`+issueServerURL(r)+`/api/v3/repos/o/r/issues?page=1>; rel="next"`)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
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

func TestGitHubIssueAPIErrorIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"message":"token leaked"}`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token leaked")
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.GetIssue(context.Background(), "o", "r", 1)
	if err == nil || strings.Contains(err.Error(), "token leaked") {
		t.Fatalf("unsafe error: %v", err)
	}
}

func TestGitHubIssueMalformedAndLabelMutationVerification(t *testing.T) {
	labelPresent := false
	createCalls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, "/labels") {
			if strings.Contains(path, "/issues/") {
				if r.Method == http.MethodPost {
					labelPresent = true
					_, _ = w.Write([]byte(`[{"id":4,"node_id":"LA_bug","name":"bug"}]`))
					return
				}
				if labelPresent {
					_, _ = w.Write([]byte(`[{"id":4,"node_id":"LA_bug","name":"bug"}]`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
				return
			}
			_, _ = w.Write([]byte(`[{"id":4,"node_id":"LA_bug","name":"bug"}]`))
			return
		}
		if strings.HasSuffix(path, "/labels/bug") && r.Method == http.MethodDelete {
			labelPresent = false
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasSuffix(path, "/issues") && r.Method == http.MethodPost {
			createCalls++
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if strings.HasSuffix(path, "/issues/1") {
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte("malformed"))
				return
			}
			if r.Method == http.MethodPatch {
				_, _ = w.Write([]byte(`{"number":1}`))
				return
			}
		}
		if r.Method == http.MethodPost && strings.HasSuffix(path, "/issues/1/labels") {
			labelPresent = true
			_, _ = w.Write([]byte(`[{"id":4,"name":"bug"}]`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer s.Close()
	p, err := NewGitHub(s.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.GetIssue(context.Background(), "o", "r", 1); err == nil {
		t.Fatal("malformed response accepted")
	}
	if err = p.AddIssueLabel(context.Background(), "o", "r", 1, "4"); err != nil {
		t.Fatalf("add label: %v", err)
	}
	if err = p.RemoveIssueLabel(context.Background(), "o", "r", 1, "4"); err != nil {
		t.Fatalf("remove label: %v", err)
	}
	if labelPresent {
		t.Fatal("label remained after removal")
	}
	_, _ = p.CreateIssue(context.Background(), "o", "r", core.IssueInput{Title: "x", Body: "y"})
	if createCalls != 1 {
		t.Fatalf("ambiguous failed write attempted %d times, want one", createCalls)
	}
}

func issueServerURL(r *http.Request) string { return "http://" + r.Host }

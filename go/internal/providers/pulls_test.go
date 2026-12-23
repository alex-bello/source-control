package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	forgejo "codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v4"
	"git.dageniusal.top/operator/source-control/go/internal/core"
	gh "github.com/google/go-github/v93/github"
)

func TestNormalizePullRequestsPreservesNullableProviderFields(t *testing.T) {
	draft, mergeable := true, false
	github := normalizeGitHubPull(&gh.PullRequest{Number: ptr(12), Title: ptr("draft"), State: ptr("open"), Draft: &draft, Mergeable: &mergeable, Base: &gh.PullRequestBranch{Ref: ptr("main")}, Head: &gh.PullRequestBranch{Ref: ptr("feature")}})
	if github.Number != 12 || github.Base != "main" || github.Head != "feature" || github.Draft == nil || !*github.Draft || github.Mergeable == nil || *github.Mergeable {
		t.Fatalf("unexpected GitHub normalization: %#v", github)
	}
	missing := normalizeGitHubPull(&gh.PullRequest{Number: ptr(1)})
	if missing.Draft != nil || missing.Mergeable != nil {
		t.Fatalf("missing fields should remain null: %#v", missing)
	}

	forgejoPR := normalizeForgejoPull(&forgejo.PullRequest{Index: 9, Title: "ready", State: forgejo.StateOpen, HTMLURL: "https://forgejo.test/o/r/pulls/9", Draft: false, Mergeable: true, Base: &forgejo.PRBranchInfo{Ref: "main"}, Head: &forgejo.PRBranchInfo{Ref: "topic"}})
	if forgejoPR.Number != 9 || forgejoPR.URL == "" || forgejoPR.Draft == nil || *forgejoPR.Draft || forgejoPR.Mergeable == nil || !*forgejoPR.Mergeable || forgejoPR.Base != "main" || forgejoPR.Head != "topic" {
		t.Fatalf("unexpected Forgejo normalization: %#v", forgejoPR)
	}
}

func TestGitHubPullListPaginatesAndNormalizes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/repos/acme/widget/pulls" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"number":2,"title":"second","state":"open","html_url":"https://github.test/pull/2","draft":true,"base":{"ref":"main"},"head":{"ref":"topic"}}]`))
			return
		}
		w.Header().Set("Link", "<"+serverURL(r)+"/api/v3/repos/acme/widget/pulls?page=2>; rel=\"next\"")
		_, _ = w.Write([]byte(`[{"number":1,"title":"first","state":"open","html_url":"https://github.test/pull/1","draft":false}]`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := p.ListPullRequests(context.Background(), "acme", "widget", "open", 30)
	if err != nil || len(rows) != 2 || rows[1].Number != 2 || rows[1].Head != "topic" || rows[1].Draft == nil || !*rows[1].Draft {
		t.Fatalf("ListPullRequests = %#v, %v", rows, err)
	}
}

func TestPullListsStopAtRequestedLimit(t *testing.T) {
	for _, kind := range []string{"github", "forgejo"} {
		t.Run(kind, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/version") {
					_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
					return
				}
				requests++
				w.Header().Set("Link", `<`+serverURL(r)+r.URL.Path+`?page=2>; rel="next"`)
				if kind == "github" {
					_, _ = w.Write([]byte(`[{"number":1,"title":"one","state":"open"},{"number":2,"title":"two","state":"open"}]`))
				} else {
					_, _ = w.Write([]byte(`[{"number":1,"title":"one","state":"open"},{"number":2,"title":"two","state":"open"}]`))
				}
			}))
			defer server.Close()
			var rows []core.PullRequest
			var err error
			if kind == "github" {
				p, e := NewGitHub(server.URL, "token")
				if e != nil {
					t.Fatal(e)
				}
				rows, err = p.ListPullRequests(context.Background(), "o", "r", "open", 1)
			} else {
				p, e := NewForgejo(server.URL, "token")
				if e != nil {
					t.Fatal(e)
				}
				rows, err = p.ListPullRequests(context.Background(), "o", "r", "open", 1)
			}
			if err != nil || len(rows) != 1 || requests != 1 {
				t.Fatalf("rows=%#v requests=%d err=%v", rows, requests, err)
			}
		})
	}
}

func TestGitHubPullPaginationStopsAtPageLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Link", "<"+serverURL(r)+"/api/v3/repos/acme/widget/pulls?page=1>; rel=\"next\"")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ListPullRequests(context.Background(), "acme", "widget", "open", 30)
	if err == nil || !strings.Contains(err.Error(), "maximum of 100 pages") {
		t.Fatalf("expected pagination limit error, got %v", err)
	}
	if requests != maxPaginationPages {
		t.Fatalf("made %d requests, want %d", requests, maxPaginationPages)
	}
}

func TestForgejoPullListNormalizes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
			return
		}
		if r.URL.Path != "/api/v1/repos/acme/widget/pulls" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{"number":3,"title":"draft","state":"open","html_url":"https://forgejo.test/pulls/3","draft":true,"mergeable":false,"base":{"ref":"main"},"head":{"ref":"topic"}}]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := p.ListPullRequests(context.Background(), "acme", "widget", "open", 30)
	if err != nil || len(rows) != 1 || rows[0].Number != 3 || rows[0].URL == "" || rows[0].Draft == nil || !*rows[0].Draft {
		t.Fatalf("ListPullRequests = %#v, %v", rows, err)
	}
}

func TestForgejoPullPaginationStopsAtPageLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
			return
		}
		requests++
		w.Header().Set("Link", "<http://"+r.Host+"/api/v1/repos/acme/widget/pulls?page=1>; rel=\"next\"")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	p, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ListPullRequests(context.Background(), "acme", "widget", "open", 30)
	if err == nil || !strings.Contains(err.Error(), "maximum of 100 pages") {
		t.Fatalf("expected pagination limit error, got %v", err)
	}
	if requests != maxPaginationPages {
		t.Fatalf("made %d requests, want %d", requests, maxPaginationPages)
	}
}

func TestWIPPrefixesAreConfigurableAndCaseInsensitive(t *testing.T) {
	t.Setenv("SC_WIP_PREFIXES", "Draft:, [WIP]")
	for _, title := range []string{"draft: Add commands", "[wip] Add commands"} {
		if !hasWIPPrefix(title) {
			t.Errorf("hasWIPPrefix(%q) = false", title)
		}
	}
	if got, ok := removeWIPPrefix("Draft: Add commands"); !ok || got != "Add commands" {
		t.Fatalf("removeWIPPrefix = %q, %v", got, ok)
	}
}

func TestForgejoPullCommentsPaginate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			rows := make([]map[string]any, 50)
			for i := range rows {
				rows[i] = map[string]any{"id": i + 1, "body": "comment", "html_url": "https://forgejo.test/comment"}
			}
			_ = json.NewEncoder(w).Encode(rows)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[{"id":51,"body":"last","html_url":"https://forgejo.test/comment/51"}]`))
			return
		}
		t.Errorf("unexpected page request: %s", r.URL.String())
	}))
	defer server.Close()
	p := &Forgejo{host: server.URL, token: "secret"}
	rows, err := p.ListPullRequestComments(context.Background(), "acme", "widget", 5)
	if err != nil || len(rows) != 51 || rows[50].Body != "last" {
		t.Fatalf("comments=%d err=%v", len(rows), err)
	}
}

func TestForgejoPullCommentsStopAtPageLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		rows := make([]map[string]any, 50)
		for i := range rows {
			rows[i] = map[string]any{"id": i + 1, "body": "comment", "html_url": "https://forgejo.test/comment"}
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	defer server.Close()
	p := &Forgejo{host: server.URL, token: "secret"}
	_, err := p.ListPullRequestComments(context.Background(), "acme", "widget", 5)
	if err == nil || !strings.Contains(err.Error(), "maximum of 100 pages") {
		t.Fatalf("expected pagination limit error, got %v", err)
	}
	if requests != maxPaginationPages {
		t.Fatalf("made %d requests, want %d", requests, maxPaginationPages)
	}
}

func TestGitHubReadyUsesGraphQLAndVerifiesReadback(t *testing.T) {
	reads, mutations := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/repos/acme/widget/pulls/7":
			reads++
			_, _ = w.Write([]byte(`{"number":7,"node_id":"PR_node","draft":false}`))
		case "/api/graphql":
			mutations++
			if r.Method != http.MethodPost {
				t.Errorf("graphql method=%s", r.Method)
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !strings.Contains(fmt.Sprint(body["query"]), "markPullRequestReadyForReview") {
				t.Errorf("unexpected query: %#v", body)
			}
			_, _ = w.Write([]byte(`{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":false}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := NewGitHub(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.MarkPullRequestReady(context.Background(), "acme", "widget", 7); err != nil {
		t.Fatal(err)
	}
	if reads != 2 || mutations != 1 {
		t.Fatalf("reads=%d mutations=%d", reads, mutations)
	}
}

func TestBothAdaptersAdvertisePullRequests(t *testing.T) {
	gh, err := NewGitHub("https://api.github.com", "token")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	fc, err := NewForgejo(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []interface {
		Capabilities(context.Context) (core.CapabilitySet, error)
	}{gh, fc} {
		caps, err := provider.Capabilities(context.Background())
		if err != nil || !caps.Pulls {
			t.Fatalf("pull capability = %#v, %v", caps, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

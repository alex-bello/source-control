package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestPullRequestMutationsForBothProviders(t *testing.T) {
	for _, provider := range []string{"github", "forgejo"} {
		t.Run(provider, func(t *testing.T) {
			mergeMethodsSeen := map[string]bool{}
			closeBodySeen := false
			methods := []core.PullRequestMergeMethod{core.PullRequestMerge, core.PullRequestSquash, core.PullRequestRebase}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if provider == "github" {
					switch {
					case r.Method == http.MethodPut && r.URL.Path == "/api/v3/repos/acme/widget/pulls/7/merge":
						var body map[string]string
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Errorf("merge request body=%v err=%v", body, err)
						} else if !containsMergeMethod(methods, body["merge_method"]) {
							t.Errorf("unexpected GitHub merge method %q", body["merge_method"])
						} else {
							mergeMethodsSeen[body["merge_method"]] = true
						}
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(`{"sha":"abc","merged":true}`))
					case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/widget/pulls/7/merge":
						w.WriteHeader(http.StatusNoContent)
					case r.Method == http.MethodPatch && r.URL.Path == "/api/v3/repos/acme/widget/pulls/8":
						var body map[string]any
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["state"] != "closed" {
							t.Errorf("GitHub close request body=%v err=%v", body, err)
						} else {
							closeBodySeen = true
						}
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(`{"number":8,"state":"closed","html_url":"https://github.test/pull/8"}`))
					case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/widget/pulls/8":
						_, _ = w.Write([]byte(`{"number":8,"state":"closed","html_url":"https://github.test/pull/8"}`))
					default:
						http.NotFound(w, r)
					}
					return
				}
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/version":
					_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
				case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/acme/widget/pulls/7/merge":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("merge request body=%v err=%v", body, err)
					} else if method, ok := body["Do"].(string); !ok || !containsMergeMethod(methods, method) {
						t.Errorf("unexpected Forgejo merge method %v", body["Do"])
					} else {
						mergeMethodsSeen[method] = true
					}
					_, _ = w.Write([]byte(`true`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/acme/widget/pulls/7":
					_, _ = w.Write([]byte(`{"number":7,"state":"closed","merged":true}`))
				case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/repos/acme/widget/pulls/8":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["state"] != "closed" {
						t.Errorf("Forgejo close request body=%v err=%v", body, err)
					} else {
						closeBodySeen = true
					}
					_, _ = w.Write([]byte(`{"number":8,"state":"closed"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/acme/widget/pulls/8":
					_, _ = w.Write([]byte(`{"number":8,"state":"closed"}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			var mutations core.PullRequestMutationsV1
			if provider == "github" {
				p, err := NewGitHub(server.URL, "token")
				if err != nil {
					t.Fatal(err)
				}
				mutations = p
			} else {
				p, err := NewForgejo(server.URL, "token")
				if err != nil {
					t.Fatal(err)
				}
				mutations = p
			}
			for _, method := range methods {
				if err := mutations.MergePullRequest(context.Background(), "acme", "widget", 7, method); err != nil {
					t.Fatalf("MergePullRequest(%s): %v", method, err)
				}
			}
			if err := mutations.ClosePullRequest(context.Background(), "acme", "widget", 8); err != nil {
				t.Fatalf("ClosePullRequest: %v", err)
			}
			for _, method := range methods {
				if !mergeMethodsSeen[string(method)] {
					t.Errorf("merge method %q was not sent to %s", method, provider)
				}
			}
			if !closeBodySeen {
				t.Fatalf("close request state was not verified for %s", provider)
			}
		})
	}
}

func containsMergeMethod(methods []core.PullRequestMergeMethod, candidate string) bool {
	for _, method := range methods {
		if string(method) == candidate {
			return true
		}
	}
	return false
}

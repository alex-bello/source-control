package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDifferentialRepositoryLabelsAndAuthStatus(t *testing.T) {
	t.Run("repository view", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/repos/owner/repo" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"full_name":"owner/repo","description":"desc","html_url":"https://github.com/owner/repo","private":false,"fork":false,"default_branch":"main"}`))
		}))
		defer server.Close()
		ts := runTSStub(t, `printf '%s\n' '{"nameWithOwner":"owner/repo","description":"desc","url":"https://github.com/owner/repo","visibility":"PUBLIC","isFork":false,"defaultBranchRef":{"name":"main"}}'`, []string{"--provider", "github", "--repo", "owner/repo", "repo", "view"})
		goResult := runGoWithServer(t, server, []string{"repo", "view", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "repo.view", tsEnv, goEnv, "provider", "operation", "repository")
		tsItem := tsEnv["item"].(map[string]any)
		goItem := goEnv["item"].(map[string]any)
		if !reflect.DeepEqual(tsItem, goItem) {
			t.Fatalf("repository normalized item differs: TypeScript=%v Go=%v", tsItem, goItem)
		}
	})

	t.Run("Forgejo repository view preserves unknown visibility", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/version":
				_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
			case "/api/v1/repos/owner/repo":
				_, _ = w.Write([]byte(`{"full_name":"owner/repo","description":"desc","html_url":"https://forgejo.test/owner/repo","fork":false,"default_branch":"main"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		t.Setenv("FORGEJO_TOKEN", "differential-test-token")
		ts := runTSForgejoRepoStub(t, `if [ "$1 $2" = "repos list" ]; then printf '%s\n' '[{"owner":"owner","name":"repo","description":"desc","url":"https://forgejo.test/owner/repo","type":"repo","default_branch":"main"}]'; else printf '%s\n' '[]'; fi`, []string{"--provider", "forgejo", "--repo", "owner/repo", "repo", "view"})
		goResult := runGoWithServer(t, server, []string{"repo", "view", "--provider", "forgejo", "--host", server.URL, "--repo", "owner/repo"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "repo.view Forgejo unknown visibility", tsEnv, goEnv, "provider", "operation", "repository")
		tsItem := tsEnv["item"].(map[string]any)
		goItem := goEnv["item"].(map[string]any)
		if !reflect.DeepEqual(tsItem, goItem) {
			t.Fatalf("unknown repository visibility differs: TypeScript=%v Go=%v", tsItem, goItem)
		}
		if goItem["visibility"] != nil {
			t.Fatalf("omitted Forgejo visibility should remain null: %v", goItem)
		}
	})

	t.Run("label list", func(t *testing.T) {
		server := labelServer(t, false)
		ts := runTSStub(t, `printf '%s\n' '[{"id":"LA_bug","name":"bug","color":"ff0000","description":"bug label"}]'`, []string{"--provider", "github", "--repo", "owner/repo", "label", "list"})
		goResult := runGoWithServer(t, server, []string{"label", "list", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "label.list", tsEnv, goEnv, "provider", "operation", "repository")
		tsRows := tsEnv["items"].([]any)
		goRows := goEnv["items"].([]any)
		assertLabelSemantics(t, tsRows, goRows)
	})

	t.Run("label create", func(t *testing.T) {
		server := labelServer(t, false)
		ts := runTSStub(t, `printf '%s\n' ''`, []string{"--provider", "github", "--repo", "owner/repo", "label", "create", "--name", "bug", "--color", "ff0000", "--description", "bug label"})
		goResult := runGoWithServer(t, server, []string{"label", "create", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--name", "bug", "--color", "ff0000", "--description", "bug label"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "label.create", tsEnv, goEnv, "provider", "operation", "repository", "name", "success", "output")
		if tsEnv["success"] != true || goEnv["name"] != "bug" {
			t.Fatalf("created label name differs: TypeScript=%v Go=%v", tsEnv, goEnv)
		}
	})

	t.Run("label delete", func(t *testing.T) {
		server := labelServer(t, true)
		state := filepath.Join(t.TempDir(), "deleted")
		stub := `if [ "$1 $2" = "label list" ]; then if [ -f "` + state + `" ]; then printf '%s\n' '[]'; else printf '%s\n' '[{"id":"LA_bug","name":"bug","color":"ff0000","description":"bug label"}]'; fi; elif [ "$1 $2" = "label delete" ]; then touch "` + state + `"; else exit 3; fi`
		ts := runTSStub(t, stub, []string{"--provider", "github", "--repo", "owner/repo", "label", "delete", "--id", "LA_bug"})
		goResult := runGoWithServer(t, server, []string{"label", "delete", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--id", "LA_bug"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "label.delete", tsEnv, goEnv, "provider", "operation", "repository", "label_id", "success")
	})

	t.Run("auth status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/user" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"login":"alice"}`))
		}))
		defer server.Close()
		t.Setenv("GITHUB_TOKEN", "test-auth-token")
		t.Setenv("GH_TOKEN", "")
		ts := runTSStub(t, `exit 0`, []string{"--provider", "github", "--repo", "owner/repo", "auth", "status"})
		goResult := runGoWithServer(t, server, []string{"auth", "status", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"})
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goResult, &goEnv)
		assertFields(t, "auth.status", tsEnv, goEnv, "provider", "operation", "repository", "authenticated")
		tsTool := tsEnv["tool"].(map[string]any)
		goTool := goEnv["tool"].(map[string]any)
		for _, key := range []string{"tool", "minimum", "version", "supported"} {
			if !reflect.DeepEqual(tsTool[key], goTool[key]) {
				t.Errorf("auth.status tool field %s differs: TypeScript=%v Go=%v", key, tsTool[key], goTool[key])
			}
		}
		if goEnv["account"] != "alice" || goEnv["credential_source"] != "environment" {
			t.Fatalf("Go auth status missing account/source: %v", goEnv)
		}
	})

	t.Run("invalid auth status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v3/user" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()
		t.Setenv("GITHUB_TOKEN", "invalid-auth-token")
		t.Setenv("GH_TOKEN", "")
		ts := runTSStub(t, `exit 1`, []string{"--provider", "github", "--repo", "owner/repo", "auth", "status"})
		var goOut, goErr bytes.Buffer
		if code := Execute([]string{"auth", "status", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}, &goOut, &goErr); code != 0 {
			t.Fatalf("Go auth status exit=%d stderr=%q", code, goErr.String())
		}
		var tsEnv, goEnv map[string]any
		decode(t, ts, &tsEnv)
		decode(t, goOut.Bytes(), &goEnv)
		assertFields(t, "auth.status invalid token", tsEnv, goEnv, "provider", "operation", "repository", "authenticated")
		if goEnv["authenticated"] != false || goEnv["tool"] == nil {
			t.Fatalf("invalid auth status did not preserve envelope: %v", goEnv)
		}
	})

	t.Run("delete rejects duplicate names", func(t *testing.T) {
		deleted := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v3/repos/owner/repo/labels" && r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`[{"id":1,"node_id":"LA_one","name":"bug"},{"id":2,"node_id":"LA_two","name":"bug"}]`))
				return
			}
			if r.URL.Path == "/api/v3/repos/owner/repo/labels/bug" && r.Method == http.MethodDelete {
				deleted = true
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()
		t.Setenv("GITHUB_TOKEN", "differential-test-token")
		var out, stderr bytes.Buffer
		code := Execute([]string{"label", "delete", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--id", "LA_one"}, &out, &stderr)
		if code != 8 || out.Len() != 0 || deleted {
			t.Fatalf("ambiguous label delete exit=%d output=%q deleted=%v stderr=%q", code, out.String(), deleted, stderr.String())
		}
	})

	t.Run("delete verifies only requested ID changed", func(t *testing.T) {
		deleted := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/v3/repos/owner/repo/labels" && r.Method == http.MethodGet:
				_, _ = w.Write([]byte(`[{"id":1,"node_id":"LA_bug","name":"bug"},{"id":2,"node_id":"LA_keep","name":"keep"}]`))
			case r.URL.Path == "/api/v3/repos/owner/repo/labels/bug" && r.Method == http.MethodDelete:
				deleted = true
				w.WriteHeader(http.StatusNoContent)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		t.Setenv("GITHUB_TOKEN", "differential-test-token")
		var out, stderr bytes.Buffer
		code := Execute([]string{"label", "delete", "--provider", "github", "--host", server.URL, "--repo", "owner/repo", "--id", "LA_bug"}, &out, &stderr)
		if code != 8 || out.Len() != 0 || !deleted {
			t.Fatalf("unverified label delete exit=%d output=%q deleted=%v stderr=%q", code, out.String(), deleted, stderr.String())
		}
	})

	t.Run("Forgejo label create verifies visibility", func(t *testing.T) {
		visible := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/api/v1/repos/owner/repo/labels" && r.Method == http.MethodGet:
				if visible {
					_, _ = w.Write([]byte(`[{"id":4,"name":"feature","color":"00ff00","description":"new label"}]`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
			case r.URL.Path == "/api/v1/repos/owner/repo/labels" && r.Method == http.MethodPost:
				visible = true
				_, _ = w.Write([]byte(`{"id":4,"name":"feature","color":"00ff00","description":"new label"}`))
			case r.URL.Path == "/api/v1/version":
				_, _ = w.Write([]byte(`{"version":"8.0.0"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		t.Setenv("FORGEJO_TOKEN", "differential-test-token")
		var out, stderr bytes.Buffer
		code := Execute([]string{"label", "create", "--provider", "forgejo", "--host", server.URL, "--repo", "owner/repo", "--name", "feature", "--color", "00ff00", "--description", "new label"}, &out, &stderr)
		if code != 0 {
			t.Fatalf("Forgejo create exit=%d stderr=%q", code, stderr.String())
		}
		var envelope map[string]any
		decode(t, out.Bytes(), &envelope)
		if envelope["success"] != true || envelope["name"] != "feature" || !visible {
			t.Fatalf("Forgejo create wasn't verified visible: %v visible=%v", envelope, visible)
		}
	})
}

func runTSStub(t *testing.T, script string, args []string) []byte {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "gh")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	argv := append([]string{filepath.Join(repoRoot(t), "scripts", "sc")}, args...)
	cmd := exec.Command("node", argv...)
	cmd.Env = append(os.Environ(), "SC_SKIP_VERSION_CHECK=1", "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("TypeScript CLI %v: %v", args, err)
	}
	return out
}

func runTSForgejoRepoStub(t *testing.T, script string, args []string) []byte {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "tea")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	argv := append([]string{filepath.Join(repoRoot(t), "scripts", "sc")}, args...)
	cmd := exec.Command("node", argv...)
	cmd.Env = append(os.Environ(), "SC_SKIP_VERSION_CHECK=1", "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("TypeScript Forgejo CLI %v: %v", args, err)
	}
	return out
}

func runGoWithServer(t *testing.T, server *httptest.Server, args []string) []byte {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")
	var out, stderr bytes.Buffer
	if code := Execute(args, &out, &stderr); code != 0 {
		t.Fatalf("Go CLI %v exit=%d stderr=%q", args, code, stderr.String())
	}
	return out.Bytes()
}

func labelServer(t *testing.T, includeDelete bool) *httptest.Server {
	t.Helper()
	deleted := false
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case path == "/api/v3/repos/owner/repo/labels" && r.Method == http.MethodGet:
			if deleted {
				_, _ = w.Write([]byte(`[]`))
			} else {
				_, _ = w.Write([]byte(`[{"id":1,"node_id":"LA_bug","name":"bug","color":"ff0000","description":"bug label"}]`))
			}
		case path == "/api/v3/repos/owner/repo/labels" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":1,"node_id":"LA_bug","name":"bug","color":"ff0000","description":"bug label"}`))
		case includeDelete && path == "/api/v3/repos/owner/repo/labels/bug" && r.Method == http.MethodDelete:
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
}

func decode(t *testing.T, raw []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(raw, dest); err != nil {
		t.Fatalf("decode JSON: %v; raw=%s", err, raw)
	}
}

func assertFields(t *testing.T, operation string, ts, goOutput map[string]any, fields ...string) {
	t.Helper()
	for _, key := range fields {
		if !reflect.DeepEqual(ts[key], goOutput[key]) {
			t.Errorf("%s field %s differs: TypeScript=%v Go=%v", operation, key, ts[key], goOutput[key])
		}
	}
}

func assertLabelSemantics(t *testing.T, tsRows, goRows []any) {
	t.Helper()
	if len(tsRows) != 1 || len(goRows) != 1 {
		t.Fatalf("label rows differ: TypeScript=%v Go=%v", tsRows, goRows)
	}
	tsLabel := tsRows[0].(map[string]any)
	goLabel := goRows[0].(map[string]any)
	for _, key := range []string{"name", "color", "description"} {
		if tsLabel[key] != goLabel[key] {
			t.Errorf("label %s differs: TypeScript=%v Go=%v", key, tsLabel[key], goLabel[key])
		}
	}
	if tsLabel["id"] != goLabel["id"] {
		t.Errorf("label id differs: TypeScript=%v Go=%v", tsLabel["id"], goLabel["id"])
	}
}

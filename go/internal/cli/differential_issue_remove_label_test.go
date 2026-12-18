package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDifferentialIssueRemoveLabel(t *testing.T) {
	const issuePath = "/api/v3/repos/owner/repo/issues/7/labels"
	labels := []map[string]any{
		{"id": 11, "node_id": "LA_bug", "name": "bug", "color": "ff0000"},
		{"id": 12, "node_id": "LA_keep", "name": "keep", "color": "00ff00"},
	}
	remainingLabels := labels
	removed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v3/repos/owner/repo/issues/7" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"number":7,"title":"Example","state":"open"}`))
		case r.URL.Path == "/api/v3/repos/owner/repo/issues/7/labels" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(remainingLabels)
		case r.URL.Path == "/api/v3/repos/owner/repo/labels" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(labels)
		case r.URL.Path == issuePath+"/bug" && r.Method == http.MethodDelete:
			removed = true
			remainingLabels = labels[1:]
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GITHUB_TOKEN", "differential-test-token")
	t.Setenv("GH_TOKEN", "")

	stateFile := filepath.Join(t.TempDir(), "label-removed")
	stub := `case "$1 $2" in
  'label list') printf '%s\n' '[{"id":"LA_bug","name":"bug","color":"ff0000"},{"id":"LA_keep","name":"keep","color":"00ff00"}]' ;;
  'issue view') if [ -f "` + stateFile + `" ]; then printf '%s\n' '{"number":7,"labels":[{"id":"LA_keep","name":"keep"}]}' ; else printf '%s\n' '{"number":7,"labels":[{"id":"LA_bug","name":"bug"},{"id":"LA_keep","name":"keep"}]}' ; fi ;;
  'issue edit') touch "` + stateFile + `" ;;
  *) exit 3 ;;
esac`
	tsRaw := runTSStub(t, stub, []string{"--provider", "github", "--repo", "owner/repo", "issue", "remove-label", "7", "--id", "LA_bug"})
	var goOut, goErr bytes.Buffer
	args := []string{"issue", "remove-label", "7", "--id", "LA_bug", "--provider", "github", "--host", server.URL, "--repo", "owner/repo"}
	if code := Execute(args, &goOut, &goErr); code != 0 {
		t.Fatalf("Go CLI exit=%d stderr=%q", code, goErr.String())
	}
	var tsEnvelope, goEnvelope map[string]any
	if err := json.Unmarshal(tsRaw, &tsEnvelope); err != nil {
		t.Fatalf("parse TypeScript output: %v", err)
	}
	if err := json.Unmarshal(goOut.Bytes(), &goEnvelope); err != nil {
		t.Fatalf("parse Go output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository", "issue_number", "label_id", "success"} {
		if !reflect.DeepEqual(tsEnvelope[key], goEnvelope[key]) {
			t.Errorf("issue.remove-label %s differs: TypeScript=%v Go=%v", key, tsEnvelope[key], goEnvelope[key])
		}
	}
	if tsEnvelope["label_id"] != "LA_bug" || tsEnvelope["success"] != true {
		t.Fatalf("unexpected TypeScript remove-label result: %v", tsEnvelope)
	}
	if !removed {
		t.Fatal("GitHub API mock did not receive label removal")
	}
	remaining := []string{}
	for _, label := range remainingLabels {
		remaining = append(remaining, label["name"].(string))
	}
	if !reflect.DeepEqual(remaining, []string{"keep"}) {
		t.Fatalf("unexpected remaining issue labels: %v", remaining)
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Fatalf("TypeScript stub did not remove requested label: %v", err)
	}
}

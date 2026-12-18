package core

import (
	"encoding/json"
	"testing"
)

func TestPullRequestEnvelopePreservesUnavailableProviderFields(t *testing.T) {
	ready := false
	pr := PullRequest{Number: 7, Title: "change", URL: "https://example.invalid/pulls/7", Base: "main", Head: "feature", Draft: &ready}
	data, err := json.Marshal(pr)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["draft"] != false || got["mergeable"] != nil {
		t.Fatalf("unexpected normalized fields: %s", data)
	}
}

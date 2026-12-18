package cli

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCapabilitiesDefaultSyntaxDetectsOriginLikeTypeScript(t *testing.T) {
	root := repoRoot(t)
	tsOutput := runTypeScript(t, root, "capabilities")
	var tsFields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(tsOutput), &tsFields); err != nil {
		t.Fatalf("parse TypeScript capabilities output: %v", err)
	}
	var goOutput, goStderr bytes.Buffer
	if code := Execute([]string{"capabilities"}, &goOutput, &goStderr); code != 0 {
		t.Fatalf("Go capabilities exit=%d stderr=%q", code, goStderr.String())
	}
	var goFields map[string]json.RawMessage
	if err := json.Unmarshal(goOutput.Bytes(), &goFields); err != nil {
		t.Fatalf("parse Go capabilities output: %v", err)
	}
	for _, key := range []string{"provider", "operation", "repository"} {
		if string(goFields[key]) != string(tsFields[key]) {
			t.Errorf("default capabilities field %q differs: Go=%s TypeScript=%s", key, goFields[key], tsFields[key])
		}
	}
	var goCapabilities, tsCapabilities map[string]json.RawMessage
	if err := json.Unmarshal(goFields["capabilities"], &goCapabilities); err != nil {
		t.Fatalf("parse Go capabilities map: %v", err)
	}
	if err := json.Unmarshal(tsFields["capabilities"], &tsCapabilities); err != nil {
		t.Fatalf("parse TypeScript capabilities map: %v", err)
	}
	if len(goCapabilities) == 0 || len(tsCapabilities) == 0 {
		t.Fatalf("capabilities must be populated: Go=%s TypeScript=%s", goFields["capabilities"], tsFields["capabilities"])
	}
}

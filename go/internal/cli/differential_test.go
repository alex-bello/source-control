package cli

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

// TestDifferentialCommandSurfaceAndCapabilities compares the Go candidate with
// the active TypeScript CLI for the syntax and capability contract that is
// independent of provider data. Provider output is normalized to operation
// keys before comparison because Go reports group capabilities.
func TestDifferentialCommandSurfaceAndCapabilities(t *testing.T) {
	root := repoRoot(t)
	tsHelp := runTypeScript(t, root, "--help")
	var goHelp, goErr bytes.Buffer
	if code := Execute([]string{"--help"}, &goHelp, &goErr); code != 0 {
		t.Fatalf("Go help exit=%d stderr=%q", code, goErr.String())
	}
	for _, command := range []string{"provider", "capabilities", "auth", "repo", "label", "issue", "pr"} {
		if !strings.Contains(tsHelp, command) {
			t.Errorf("documented command %q is missing from TypeScript help output", command)
		}
		if !strings.Contains(goHelp.String(), command) {
			t.Errorf("documented command %q is missing from Go help output", command)
		}
	}

	for _, provider := range []string{"github", "forgejo"} {
		tsOutput := runTypeScript(t, root, "--provider", provider, "--repo", "owner/repo", "capabilities")
		var tsFields, goFields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tsOutput), &tsFields); err != nil {
			t.Fatalf("parse TypeScript %s capability envelope: %v", provider, err)
		}
		var tsEnvelope struct {
			Capabilities map[string]bool `json:"capabilities"`
		}
		if err := json.Unmarshal([]byte(tsOutput), &tsEnvelope); err != nil {
			t.Fatalf("parse TypeScript %s capabilities: %v; output=%s", provider, err, tsOutput)
		}
		var goOutput, goStderr bytes.Buffer
		if code := Execute([]string{"capabilities", "--provider", provider, "--repo", "owner/repo"}, &goOutput, &goStderr); code != 0 {
			t.Fatalf("Go %s capabilities exit=%d stderr=%q", provider, code, goStderr.String())
		}
		var goEnvelope struct {
			Capabilities core.CapabilitySet `json:"capabilities"`
		}
		if err := json.Unmarshal(goOutput.Bytes(), &goEnvelope); err != nil {
			t.Fatalf("parse Go %s capabilities: %v; output=%s", provider, err, goOutput.String())
		}
		if err := json.Unmarshal(goOutput.Bytes(), &goFields); err != nil {
			t.Fatalf("parse Go %s capability envelope: %v", provider, err)
		}
		for _, key := range []string{"provider", "operation", "repository"} {
			if _, ok := tsFields[key]; !ok {
				t.Errorf("TypeScript %s capability envelope is missing %q", provider, key)
			}
			if _, ok := goFields[key]; !ok {
				t.Errorf("Go %s capability envelope is missing normalized field %q", provider, key)
			} else if string(goFields[key]) != string(tsFields[key]) {
				t.Errorf("%s capability field %q differs: Go=%s TypeScript=%s", provider, key, goFields[key], tsFields[key])
			}
		}
		grouped := map[string]bool{
			"repo.view":          goEnvelope.Capabilities.Repository,
			"label.list":         goEnvelope.Capabilities.Labels,
			"label.create":       goEnvelope.Capabilities.Labels,
			"label.delete":       goEnvelope.Capabilities.Labels,
			"issue.list":         goEnvelope.Capabilities.Issues,
			"issue.view":         goEnvelope.Capabilities.Issues,
			"issue.comments":     goEnvelope.Capabilities.Issues,
			"issue.create":       goEnvelope.Capabilities.Issues,
			"issue.edit":         goEnvelope.Capabilities.Issues,
			"issue.remove-label": goEnvelope.Capabilities.Issues,
			"issue.close":        goEnvelope.Capabilities.Issues,
			"issue.comment":      goEnvelope.Capabilities.Issues,
			"pr.list":            goEnvelope.Capabilities.Pulls,
			"pr.view":            goEnvelope.Capabilities.Pulls,
			"pr.comments":        goEnvelope.Capabilities.Pulls,
			"pr.diff":            goEnvelope.Capabilities.Pulls,
			"pr.checks":          goEnvelope.Capabilities.Pulls,
			"pr.create":          goEnvelope.Capabilities.Pulls,
			"pr.edit":            goEnvelope.Capabilities.Pulls,
			"pr.comment":         goEnvelope.Capabilities.Pulls,
			"pr.ready":           goEnvelope.Capabilities.Pulls,
			"pr.checkout":        goEnvelope.Capabilities.Pulls,
			"pr.merge":           goEnvelope.Capabilities.PullMerge,
			"pr.close":           goEnvelope.Capabilities.PullClose,
			"review.resolve":     false,
		}
		for operation, want := range tsEnvelope.Capabilities {
			if operation == "pr.merge" || operation == "pr.close" || operation == "release.create" {
				// The Go candidate has these gated operations; the active TypeScript
				// CLI intentionally does not expose them.
				continue
			}
			if got, ok := grouped[operation]; !ok || got != want {
				t.Errorf("%s capability %s: Go=%v (known=%v), TypeScript=%v", provider, operation, got, ok, want)
			}
		}
		if !goEnvelope.Capabilities.PullMerge || !goEnvelope.Capabilities.PullClose || !goEnvelope.Capabilities.ReleaseCreate {
			t.Errorf("Go %s capabilities must report gated pull-request mutations and provider release creation", provider)
		}
		assertToolMetadataIdentity(t, provider, tsFields["tool"], goFields["tool"])
		tsProvider := runTypeScript(t, root, "--provider", provider, "--repo", "owner/repo", "provider")
		var tsProviderFields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tsProvider), &tsProviderFields); err != nil {
			t.Fatalf("parse TypeScript %s provider envelope: %v", provider, err)
		}
		var goProviderOutput, goProviderStderr bytes.Buffer
		if code := Execute([]string{"provider", "--provider", provider, "--repo", "owner/repo"}, &goProviderOutput, &goProviderStderr); code != 0 {
			t.Fatalf("Go %s provider exit=%d stderr=%q", provider, code, goProviderStderr.String())
		}
		var goProviderFields map[string]json.RawMessage
		if err := json.Unmarshal(goProviderOutput.Bytes(), &goProviderFields); err != nil {
			t.Fatalf("parse Go %s provider envelope: %v; output=%s", provider, err, goProviderOutput.String())
		}
		for _, key := range []string{"provider", "operation", "repository"} {
			if string(goProviderFields[key]) != string(tsProviderFields[key]) {
				t.Errorf("%s provider field %q differs: Go=%s TypeScript=%s", provider, key, goProviderFields[key], tsProviderFields[key])
			}
		}
		assertToolMetadataIdentity(t, provider, tsProviderFields["tool"], goProviderFields["tool"])
	}
}

func assertToolMetadataIdentity(t *testing.T, provider string, tsRaw, goRaw json.RawMessage) {
	t.Helper()
	var tsTool, goTool struct {
		Tool      string  `json:"tool"`
		Version   *string `json:"version"`
		Minimum   string  `json:"minimum"`
		Supported *bool   `json:"supported"`
	}
	if err := json.Unmarshal(tsRaw, &tsTool); err != nil {
		t.Fatalf("parse TypeScript %s tool metadata: %v", provider, err)
	}
	if err := json.Unmarshal(goRaw, &goTool); err != nil {
		t.Fatalf("parse Go %s tool metadata: %v", provider, err)
	}
	if tsTool.Tool != goTool.Tool || tsTool.Minimum != goTool.Minimum {
		t.Errorf("%s provider tool identity differs: Go=%+v TypeScript=%+v", provider, goTool, tsTool)
	}
	if goTool.Version != nil || goTool.Supported != nil {
		t.Errorf("Go %s must represent native tool version as unavailable, got %+v", provider, goTool)
	}
}

func TestDifferentialStableUsageExitCode(t *testing.T) {
	root := repoRoot(t)
	tsCommand := exec.Command("node", filepath.Join(root, "scripts", "sc"), "--provider", "github", "--repo", "owner/repo", "unknown-command")
	tsCommand.Env = append(exec.Command("env").Environ(), "SC_SKIP_VERSION_CHECK=1")
	if err := tsCommand.Run(); err == nil {
		t.Fatal("TypeScript unknown command unexpectedly succeeded")
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != core.ExitUsage {
		t.Fatalf("TypeScript unknown command error=%v; want exit %d", err, core.ExitUsage)
	}
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"unknown-command"}, &stdout, &stderr); code != core.ExitUsage {
		t.Fatalf("Go unknown command exit=%d stderr=%q; want %d", code, stderr.String(), core.ExitUsage)
	}
}

func runTypeScript(t *testing.T, root string, args ...string) string {
	t.Helper()
	commandArgs := append([]string{filepath.Join(root, "scripts", "sc")}, args...)
	command := exec.Command("node", commandArgs...)
	command.Env = append(exec.Command("env").Environ(), "SC_SKIP_VERSION_CHECK=1")
	output, err := command.Output()
	if err != nil {
		t.Fatalf("TypeScript CLI %v: %v", args, err)
	}
	return string(output)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

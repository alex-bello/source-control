package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.dageniusal.top/operator/source-control/go/internal/core"
)

func TestHelpAndVersionDoNotLaunchNativeTools(t *testing.T) {
	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "native-tool-called")
	for _, name := range []string{"gh", "tea"} {
		path := filepath.Join(binDir, name)
		contents := "#!/bin/sh\nprintf called >> '" + marker + "'\n"
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"--help"}, want: "Standalone source-control CLI"},
		{args: []string{"--version"}, want: "sc-go version dev"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Execute(tc.args, &stdout, &stderr); code != 0 {
			t.Fatalf("Execute(%v) exit = %d; stderr=%s", tc.args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Fatalf("Execute(%v) output %q does not contain %q", tc.args, stdout.String(), tc.want)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("native tool was launched; marker stat error = %v", err)
	}
}

func TestWriteDiagnosticRedactsSensitiveEnvironmentValues(t *testing.T) {
	secret := "known-environment-token-value"
	t.Setenv("SOURCE_CONTROL_API_TOKEN", secret)
	redactor := core.NewRedactorFromEnvironment(os.Environ())
	var stderr bytes.Buffer

	writeDiagnostic(&stderr, core.NewError(core.ErrorNative, "provider failure: %s", secret), redactor)
	if strings.Contains(stderr.String(), secret) {
		t.Fatalf("diagnostic leaked sensitive environment value: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "[redacted]") {
		t.Fatalf("diagnostic did not mark the sensitive environment value: %q", stderr.String())
	}
}

func TestExitCodeMapsSharedErrors(t *testing.T) {
	for _, tc := range []struct {
		kind core.ErrorKind
		want int
	}{
		{core.ErrorUsage, 2}, {core.ErrorDetection, 3}, {core.ErrorUnsupported, 4},
		{core.ErrorMissing, 5}, {core.ErrorAuthentication, 6}, {core.ErrorNative, 7},
		{core.ErrorNormalize, 8}, {core.ErrorVersion, 9},
	} {
		if got := ExitCode(&core.Error{Kind: tc.kind}); got != tc.want {
			t.Errorf("ExitCode(%s) = %d, want %d", tc.kind, got, tc.want)
		}
	}
	if got := ExitCode(nil); got != 0 {
		t.Fatalf("ExitCode(nil) = %d, want 0", got)
	}
}

func TestUnexpectedArgumentsReturnUsageDiagnostic(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("Execute exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unexpected arguments") {
		t.Fatalf("missing usage diagnostic: %q", stderr.String())
	}
}

func TestNewRootCommandCarriesInvocationRedactor(t *testing.T) {
	redactor := core.NewRedactor()
	cmd := NewRootCommand(redactor)
	if got := invocationRedactor(cmd.Context()); got != redactor {
		t.Fatalf("invocationRedactor() = %p, want %p", got, redactor)
	}
}

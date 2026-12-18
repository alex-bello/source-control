package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/spf13/cobra"
)

// Version is set by release builds with -ldflags.
var Version = "dev"

// NewRootCommand builds the standalone Go command tree. Provider commands are
// added in later migration steps; this root intentionally has no native CLI
// dependencies.
func NewRootCommand(redactor *core.Redactor) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "sc-go",
		Short:         "Standalone source-control CLI",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return core.NewError(core.ErrorUsage, "unexpected arguments")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.SetVersionTemplate("{{.Name}} version {{.Version}}\n")
	cmd.SetContext(context.WithValue(context.Background(), redactorContextKey{}, redactor))
	return cmd
}

// ExitCode maps stable application errors to the shared command contract.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var appErr *core.Error
	if !errors.As(err, &appErr) {
		return core.ExitNative
	}
	return core.ExitCodeForKind(appErr.Kind)
}

// Execute is an injectable entry point useful to command-layer tests.
func Execute(args []string, stdout, stderr io.Writer) int {
	redactor := core.NewRedactorFromEnvironment(os.Environ())
	cmd := NewRootCommand(redactor)
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &core.Error{Kind: core.ErrorUsage, Message: err.Error(), Cause: err}
	})
	if err := cmd.Execute(); err != nil {
		writeDiagnostic(stderr, err, redactor)
		return ExitCode(err)
	}
	return 0
}

func writeDiagnostic(stderr io.Writer, err error, redactor *core.Redactor) {
	fmt.Fprintln(stderr, redactor.Redact(err.Error()))
}

type redactorContextKey struct{}

func invocationRedactor(ctx context.Context) *core.Redactor {
	redactor, _ := ctx.Value(redactorContextKey{}).(*core.Redactor)
	return redactor
}

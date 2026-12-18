package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"git.dageniusal.top/operator/source-control/go/internal/providers"
	"github.com/spf13/cobra"
)

// Version is set by release builds with -ldflags.
var Version = "dev"

// NewRootCommand builds the standalone Go command tree. Provider commands are
// added in later migration steps; this root intentionally has no native CLI
// dependencies.
func NewRootCommand(redactor *core.Redactor) *cobra.Command {
	return NewRootCommandWithStore(redactor, providers.KeyringStore{})
}

// NewRootCommandWithStore allows callers to supply an OS credential store or
// an isolated test implementation without changing command behavior.
func NewRootCommandWithStore(redactor *core.Redactor, store core.CredentialStore) *cobra.Command {
	if store == nil {
		store = providers.KeyringStore{}
	}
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
	addProviderCommands(cmd, redactor, store)
	addIssueCommands(cmd, redactor, store)
	addPullRequestCommands(cmd, redactor, store)
	return cmd
}

func addProviderCommands(root *cobra.Command, redactor *core.Redactor, store core.CredentialStore) {
	capabilityProvider, capabilityHost := "", ""
	capabilities := &cobra.Command{Use: "capabilities", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, err := providerID(capabilityProvider)
		if err != nil {
			return err
		}
		caps := core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "capabilities": caps})
	}}
	capabilities.Flags().StringVar(&capabilityProvider, "provider", "", "github or forgejo")
	capabilities.Flags().StringVar(&capabilityHost, "host", "", "provider host")
	root.AddCommand(capabilities)
	auth := &cobra.Command{Use: "auth", Short: "Manage application credentials"}
	var provider, host string
	auth.PersistentFlags().StringVar(&provider, "provider", "", "github or forgejo")
	auth.PersistentFlags().StringVar(&host, "host", "", "provider host")
	login := &cobra.Command{Use: "login", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, err := providerID(provider)
		if err != nil {
			return err
		}
		host = normalizedHost(id, host)
		tokenBytes, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return core.NewError(core.ErrorUsage, "read token from stdin")
		}
		token := strings.TrimSpace(string(tokenBytes))
		if token == "" {
			return core.NewError(core.ErrorUsage, "token must be supplied on stdin")
		}
		redactor.AddSecret(token)
		p, err := makeProvider(id, host, token)
		if err != nil {
			return err
		}
		account, err := p.ValidateToken(cmd.Context())
		if err != nil {
			return core.NewError(core.ErrorAuthentication, "provider authentication failed")
		}
		if err = store.Set(cmd.Context(), providers.CredentialKey(id, host), token); err != nil {
			return core.NewError(core.ErrorAuthentication, "secure credential storage is unavailable")
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "host": host, "account": account, "authenticated": true})
	}}
	logout := &cobra.Command{Use: "logout", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, err := providerID(provider)
		if err != nil {
			return err
		}
		host = normalizedHost(id, host)
		if err = store.Delete(cmd.Context(), providers.CredentialKey(id, host)); err != nil {
			return core.NewError(core.ErrorAuthentication, "secure credential storage is unavailable")
		}
		envToken, source, err := environmentCredential(id)
		if err != nil {
			return err
		}
		result := map[string]any{
			"provider": id, "host": host,
			"environment_credential_remains": envToken != "",
		}
		if envToken != "" {
			result["credential_source"] = source
			result["authentication_validity"] = "unknown"
		} else {
			result["authenticated"] = false
		}
		return writeJSON(cmd.OutOrStdout(), result)
	}}
	status := &cobra.Command{Use: "status", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, err := providerID(provider)
		if err != nil {
			return err
		}
		host = normalizedHost(id, host)
		token, source, err := credential(cmd.Context(), id, host, store)
		if err != nil {
			return err
		}
		if token == "" {
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "host": host, "authenticated": false})
		}
		redactor.AddSecret(token)
		p, err := makeProvider(id, host, token)
		if err != nil {
			return err
		}
		account, err := p.ValidateToken(cmd.Context())
		if err != nil {
			return core.NewError(core.ErrorAuthentication, "provider authentication failed")
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "host": host, "account": account, "authenticated": true, "credential_source": source})
	}}
	auth.AddCommand(login, logout, status)
	root.AddCommand(auth)
	var repo string
	api := &cobra.Command{Use: "repo", Short: "Repository operations"}
	view := &cobra.Command{Use: "view", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, owner, name string) error {
			r, err := p.GetRepository(cmd.Context(), owner, name)
			if err != nil {
				return core.NewError(core.ErrorNative, "repository request failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "repo.view", "repository": repo, "data": r})
		})
	}}
	view.Flags().StringVar(&provider, "provider", "", "github or forgejo")
	view.Flags().StringVar(&host, "host", "", "provider host")
	view.Flags().StringVar(&repo, "repo", "", "OWNER/NAME")
	_ = view.MarkFlagRequired("repo")
	api.AddCommand(view)
	root.AddCommand(api)
	labels := &cobra.Command{Use: "label", Short: "Label operations"}
	list := labelCommand("list", &provider, &host, &repo, store, redactor)
	create := labelCommand("create", &provider, &host, &repo, store, redactor)
	deleteCmd := labelCommand("delete", &provider, &host, &repo, store, redactor)
	var name, color, description string
	create.RunE = func(cmd *cobra.Command, _ []string) error {
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			v, err := p.CreateLabel(cmd.Context(), o, r, core.Label{Name: name, Color: color, Description: description})
			if err != nil {
				return core.NewError(core.ErrorNative, "label creation failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.create", "repository": repo, "data": v})
		})
	}
	create.Flags().StringVar(&name, "name", "", "label name")
	create.Flags().StringVar(&color, "color", "808080", "hex color")
	create.Flags().StringVar(&description, "description", "", "label description")
	_ = create.MarkFlagRequired("name")
	deleteCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			if err := p.DeleteLabel(cmd.Context(), o, r, name); err != nil {
				return core.NewError(core.ErrorNative, "label deletion failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.delete", "repository": repo, "data": map[string]any{"name": name, "success": true}})
		})
	}
	deleteCmd.Flags().StringVar(&name, "name", "", "label name")
	_ = deleteCmd.MarkFlagRequired("name")
	labels.AddCommand(list, create, deleteCmd)
	root.AddCommand(labels)
	addPullRequestCommands(root, redactor, store)
}

func labelCommand(name string, provider, host, repo *string, store core.CredentialStore, redactor *core.Redactor) *cobra.Command {
	c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return withProvider(cmd, *provider, *host, *repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			rows, err := p.ListLabels(cmd.Context(), o, r)
			if err != nil {
				return core.NewError(core.ErrorNative, "label list failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.list", "repository": *repo, "data": rows})
		})
	}}
	c.Flags().StringVar(provider, "provider", "", "github or forgejo")
	c.Flags().StringVar(host, "host", "", "provider host")
	c.Flags().StringVar(repo, "repo", "", "OWNER/NAME")
	_ = c.MarkFlagRequired("repo")
	return c
}
func withProvider(cmd *cobra.Command, raw, host, repo string, store core.CredentialStore, redactor *core.Redactor, fn func(core.OperationsV1, core.ProviderID, string, string) error) error {
	id, err := providerID(raw)
	if err != nil {
		return err
	}
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return core.NewError(core.ErrorUsage, "--repo must be OWNER/NAME")
	}
	host = normalizedHost(id, host)
	token, _, err := credential(cmd.Context(), id, host, store)
	if err != nil {
		return err
	}
	if token == "" {
		return core.NewError(core.ErrorAuthentication, "login first or provide a provider token in the environment")
	}
	redactor.AddSecret(token)
	p, err := makeProvider(id, host, token)
	if err != nil {
		return core.NewError(core.ErrorDetection, "invalid provider host")
	}
	return fn(p, id, parts[0], parts[1])
}
func providerID(s string) (core.ProviderID, error) {
	switch strings.ToLower(s) {
	case "github":
		return core.ProviderGitHub, nil
	case "forgejo":
		return core.ProviderForgejo, nil
	default:
		return "", core.NewError(core.ErrorUsage, "--provider must be github or forgejo")
	}
}
func normalizedHost(id core.ProviderID, host string) string {
	if host != "" {
		return strings.TrimRight(host, "/")
	}
	if id == core.ProviderGitHub {
		return "https://api.github.com"
	}
	return ""
}
func makeProvider(id core.ProviderID, host, token string) (core.OperationsV1, error) {
	if id == core.ProviderGitHub {
		return providers.NewGitHub(host, token)
	}
	return providers.NewForgejo(host, token)
}
func credential(ctx context.Context, id core.ProviderID, host string, store core.CredentialStore) (string, string, error) {
	env, source, err := environmentCredential(id)
	if err != nil {
		return "", "", err
	}
	if env != "" {
		return env, source, nil
	}
	v, err := store.Get(ctx, providers.CredentialKey(id, host))
	if err != nil {
		return "", "", core.NewError(core.ErrorAuthentication, "secure credential storage is unavailable")
	}
	if v != "" {
		return v, "keyring", nil
	}
	return "", "", nil
}

func environmentCredential(id core.ProviderID) (string, string, error) {
	env := ""
	if id == core.ProviderGitHub {
		env = os.Getenv("GITHUB_TOKEN")
		if env == "" {
			env = os.Getenv("GH_TOKEN")
		}
	} else {
		env = os.Getenv("FORGEJO_TOKEN")
	}
	if env != "" {
		return env, "environment", nil
	}
	return "", "", nil
}
func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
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

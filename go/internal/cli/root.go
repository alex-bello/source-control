package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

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
	addReleaseCommands(cmd, redactor, store)
	return cmd
}

func addProviderCommands(root *cobra.Command, redactor *core.Redactor, store core.CredentialStore) {
	capabilityProvider, capabilityHost, capabilityRepo := "", "", ""
	remoteName := "origin"
	providerCommand := &cobra.Command{Use: "provider", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, detectedRepo, err := detectProviderIdentity(cmd, capabilityProvider, capabilityRepo, remoteName)
		if err != nil {
			return err
		}
		var repository any
		if detectedRepo != "" {
			repository = detectedRepo
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{
			"provider": id, "operation": "provider", "repository": repository,
			"tool": providerToolMetadata(id),
		})
	}}
	providerCommand.Flags().StringVar(&capabilityProvider, "provider", "", "github or forgejo")
	providerCommand.Flags().StringVar(&capabilityHost, "host", "", "provider host")
	providerCommand.Flags().StringVar(&capabilityRepo, "repo", "", "OWNER/NAME")
	providerCommand.Flags().StringVar(&remoteName, "remote", "origin", "Git remote used for provider detection")
	root.AddCommand(providerCommand)
	capabilities := &cobra.Command{Use: "capabilities", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		id, detectedRepo, err := detectProviderIdentity(cmd, capabilityProvider, capabilityRepo, remoteName)
		if err != nil {
			return err
		}
		caps := core.CapabilitySet{Repository: true, Auth: true, Labels: true, Issues: true, Pulls: true, PullMerge: true, PullClose: true, ReleaseCreate: true}
		var repository any
		if detectedRepo != "" {
			repository = detectedRepo
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{
			"provider": id, "operation": "capabilities", "repository": repository,
			"tool": providerToolMetadata(id), "capabilities": caps,
			"details": map[string]any{"scoped_labels": true, "list_limits": map[string]any{"available": true, "default": 30, "maximum": 100}},
		})
	}}
	capabilities.Flags().StringVar(&capabilityProvider, "provider", "", "github or forgejo")
	capabilities.Flags().StringVar(&capabilityHost, "host", "", "provider host")
	capabilities.Flags().StringVar(&capabilityRepo, "repo", "", "OWNER/NAME")
	capabilities.Flags().StringVar(&remoteName, "remote", "origin", "Git remote used for provider detection")
	root.AddCommand(capabilities)
	auth := &cobra.Command{Use: "auth", Short: "Manage application credentials"}
	var provider, host, authRepo string
	auth.PersistentFlags().StringVar(&provider, "provider", "", "github or forgejo")
	auth.PersistentFlags().StringVar(&host, "host", "", "provider host")
	auth.PersistentFlags().StringVar(&authRepo, "repo", "", "OWNER/NAME")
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
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "auth.status", "repository": nullableString(authRepo), "host": host, "authenticated": false, "tool": providerToolMetadata(id)})
		}
		redactor.AddSecret(token)
		p, err := makeProvider(id, host, token)
		if err != nil {
			return err
		}
		account, err := p.ValidateToken(cmd.Context())
		if err != nil {
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "auth.status", "repository": nullableString(authRepo), "host": host, "authenticated": false, "tool": providerToolMetadata(id)})
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "auth.status", "repository": nullableString(authRepo), "host": host, "account": account, "authenticated": true, "credential_source": source, "tool": providerToolMetadata(id)})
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
			item := map[string]any{"name": r.FullName, "description": nullableString(r.Description), "url": nullableString(r.URL), "visibility": r.Visibility, "fork": r.Fork, "defaultBranch": nullableString(r.DefaultBranch)}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "repo.view", "repository": repo, "item": item})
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
			created, err := p.CreateLabel(cmd.Context(), o, r, core.Label{Name: name, Color: color, Description: description})
			if err != nil {
				return core.NewError(core.ErrorNative, "label creation failed")
			}
			if id == core.ProviderForgejo {
				visible, err := p.ListLabels(cmd.Context(), o, r)
				if err != nil {
					return core.NewError(core.ErrorNormalize, "could not verify created label")
				}
				found := false
				for _, label := range visible {
					if label.Name == created.Name {
						found = true
						break
					}
				}
				if !found {
					return core.NewError(core.ErrorNormalize, "created label was not visible after creation")
				}
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.create", "repository": repo, "name": name, "success": true, "output": ""})
		})
	}
	create.Flags().StringVar(&name, "name", "", "label name")
	create.Flags().StringVar(&color, "color", "808080", "hex color")
	create.Flags().StringVar(&description, "description", "", "label description")
	_ = create.MarkFlagRequired("name")
	var labelID string
	deleteCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			rows, err := p.ListLabels(cmd.Context(), o, r)
			if err != nil {
				return core.NewError(core.ErrorNative, "label list failed")
			}
			labelName := ""
			matches := 0
			for _, row := range rows {
				if row.ID == labelID {
					labelName = row.Name
					matches++
				}
			}
			if matches != 1 {
				return core.NewError(core.ErrorNormalize, "label ID did not resolve uniquely")
			}
			nameMatches := 0
			for _, row := range rows {
				if row.Name == labelName {
					nameMatches++
				}
			}
			if nameMatches != 1 {
				return core.NewError(core.ErrorNormalize, "label name is ambiguous")
			}
			if err := p.DeleteLabel(cmd.Context(), o, r, labelName); err != nil {
				return core.NewError(core.ErrorNative, "label deletion failed")
			}
			after, err := p.ListLabels(cmd.Context(), o, r)
			if err != nil {
				return core.NewError(core.ErrorNormalize, "could not verify label deletion")
			}
			beforeIDs := make([]string, 0, len(rows))
			afterIDs := make([]string, 0, len(after))
			for _, row := range rows {
				if row.ID != labelID {
					beforeIDs = append(beforeIDs, row.ID)
				}
			}
			for _, row := range after {
				if row.ID == labelID {
					return core.NewError(core.ErrorNormalize, "label ID remains after deletion")
				}
				afterIDs = append(afterIDs, row.ID)
			}
			sort.Strings(beforeIDs)
			sort.Strings(afterIDs)
			if !equalStrings(beforeIDs, afterIDs) {
				return core.NewError(core.ErrorNormalize, "label deletion changed an unexpected label ID")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.delete", "repository": repo, "label_id": labelID, "success": true})
		})
	}
	deleteCmd.Flags().StringVar(&labelID, "id", "", "label ID")
	_ = deleteCmd.MarkFlagRequired("id")
	labels.AddCommand(list, create, deleteCmd)
	root.AddCommand(labels)
	addPullRequestCommands(root, redactor, store)
}

func providerToolMetadata(id core.ProviderID) map[string]any {
	tool, minimum := "gh", "2.57.0"
	if id == core.ProviderForgejo {
		tool, minimum = "tea", "0.15.0"
	}
	// The Go implementation makes direct API calls and does not depend on the
	// native CLI, so its local version/support state is intentionally unknown.
	return map[string]any{"tool": tool, "version": nil, "minimum": minimum, "supported": nil}
}

func detectProviderIdentity(cmd *cobra.Command, selectedProvider, selectedRepo, remoteName string) (core.ProviderID, string, error) {
	if selectedProvider != "" {
		id, err := providerID(selectedProvider)
		return id, selectedRepo, err
	}
	if strings.TrimSpace(remoteName) == "" {
		return "", "", core.NewError(core.ErrorUsage, "--remote must not be empty")
	}
	output, err := exec.CommandContext(cmd.Context(), "git", "remote", "get-url", remoteName).Output()
	if err != nil {
		return "", "", core.NewError(core.ErrorDetection, "provider could not be detected from Git remote %q", remoteName)
	}
	host, repository, ok := parseGitRemote(strings.TrimSpace(string(output)))
	if !ok {
		return "", "", core.NewError(core.ErrorDetection, "provider could not be detected from Git remote %q", remoteName)
	}
	repository = strings.TrimSuffix(strings.Trim(repository, "/"), ".git")
	parts := strings.Split(repository, "/")
	if len(parts) < 2 {
		return "", "", core.NewError(core.ErrorDetection, "repository could not be parsed from Git remote %q", remoteName)
	}
	repository = strings.Join(parts[len(parts)-2:], "/")
	if strings.EqualFold(host, "github.com") {
		return core.ProviderGitHub, repository, nil
	}
	apiHost := "https://" + host
	if err := providers.ValidateProviderHost(apiHost); err != nil {
		return "", "", core.NewError(core.ErrorDetection, "provider could not be detected from Git remote %q; pass --provider forgejo for a known Forgejo host", remoteName)
	}
	if !isForgejoHost(cmd.Context(), apiHost) {
		return "", "", core.NewError(core.ErrorDetection, "provider could not be detected from Git remote %q; pass --provider forgejo for a known Forgejo host", remoteName)
	}
	return core.ProviderForgejo, repository, nil
}

func isForgejoHost(ctx context.Context, host string) bool {
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	u, err := url.Parse(strings.TrimRight(host, "/") + "/api/v1/version")
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return false
	}
	return strings.TrimSpace(body.Version) != ""
}

func labelCommand(name string, provider, host, repo *string, store core.CredentialStore, redactor *core.Redactor) *cobra.Command {
	scope := "all"
	limit := 30
	c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if name == "list" && (limit < 1 || limit > 100) {
			return core.NewError(core.ErrorUsage, "--limit must be between 1 and 100")
		}
		if name == "list" && scope != "repo" && scope != "org" && scope != "all" {
			return core.NewError(core.ErrorUsage, "--scope must be repo, org, or all")
		}
		return withProvider(cmd, *provider, *host, *repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			var rows []core.Label
			var err error
			if bounded, ok := p.(core.BoundedScopedLabelLister); ok {
				rows, err = bounded.ListScopedLabelsLimited(cmd.Context(), o, r, scope, limit)
			} else {
				rows, err = p.ListScopedLabels(cmd.Context(), o, r, scope)
			}
			if err != nil {
				return core.NewError(core.ErrorNative, "label list failed")
			}
			if len(rows) > limit {
				rows = rows[:limit]
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "label.list", "repository": *repo, "items": rows})
		})
	}}
	c.Flags().StringVar(provider, "provider", "", "github or forgejo")
	c.Flags().StringVar(host, "host", "", "provider host")
	c.Flags().StringVar(repo, "repo", "", "OWNER/NAME")
	_ = c.MarkFlagRequired("repo")
	if name == "list" {
		c.Flags().StringVar(&scope, "scope", "all", "repo, org, or all label scopes")
		c.Flags().IntVar(&limit, "limit", 30, "maximum results (1-100)")
	}
	return c
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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

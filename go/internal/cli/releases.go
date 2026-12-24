package cli

import (
	"os"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/spf13/cobra"
)

func addReleaseCommands(root *cobra.Command, redactor *core.Redactor, store core.CredentialStore) {
	release := &cobra.Command{Use: "release", Short: "Provider release operations"}
	var provider, host, repo, tag, title, notesFile string
	var draft, prerelease, yes bool
	create := &cobra.Command{Use: "create", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if err := validateReleaseTag(tag); err != nil {
			return err
		}
		if strings.TrimSpace(title) == "" {
			return core.NewError(core.ErrorUsage, "--title must not be empty")
		}
		if err := requireDestructiveOptIn(yes); err != nil {
			return err
		}
		notes, err := readReleaseNotes(notesFile)
		if err != nil {
			return err
		}
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, owner, name string) error {
			releases, ok := p.(core.ReleaseOperationsV1)
			if !ok {
				return core.NewError(core.ErrorUnsupported, "provider release creation is unsupported")
			}
			created, err := releases.CreateRelease(cmd.Context(), owner, name, core.ReleaseCreateInput{TagName: tag, Title: title, Notes: notes, Draft: draft, Prerelease: prerelease})
			if err != nil {
				return core.NewError(core.ErrorNative, "provider release creation failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "release.create", "repository": repo, "success": true, "tag": created.TagName, "title": created.Title, "draft": created.Draft, "prerelease": created.Prerelease, "url": created.URL})
		})
	}}
	create.Flags().StringVar(&provider, "provider", "", "github or forgejo")
	create.Flags().StringVar(&host, "host", "", "provider host")
	create.Flags().StringVar(&repo, "repo", "", "OWNER/NAME")
	create.Flags().StringVar(&tag, "tag", "", "release tag")
	create.Flags().StringVar(&title, "title", "", "release title")
	create.Flags().StringVar(&notesFile, "notes-file", "", "path to release notes")
	create.Flags().BoolVar(&draft, "draft", false, "create as draft")
	create.Flags().BoolVar(&prerelease, "prerelease", false, "mark as prerelease")
	create.Flags().BoolVar(&yes, "yes", false, "confirm this destructive operation")
	for _, flag := range []string{"repo", "tag", "title", "notes-file"} {
		_ = create.MarkFlagRequired(flag)
	}
	release.AddCommand(create)
	root.AddCommand(release)
}

func validateReleaseTag(tag string) error {
	invalid := func() error {
		return core.NewError(core.ErrorUsage, "--tag must be a valid Git tag name")
	}
	if tag == "" || strings.TrimSpace(tag) != tag || tag == "@" || strings.Contains(tag, "..") || strings.Contains(tag, "@{") || strings.HasSuffix(tag, ".") || strings.HasSuffix(strings.ToLower(tag), ".lock") {
		return invalid()
	}
	for _, r := range tag {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return invalid()
		}
	}
	for _, part := range strings.Split(tag, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(strings.ToLower(part), ".lock") {
			return invalid()
		}
	}
	return nil
}

func readReleaseNotes(path string) (string, error) {
	if path == "" {
		return "", core.NewError(core.ErrorUsage, "--notes-file is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", core.NewError(core.ErrorMissing, "could not read release notes file")
	}
	notes := string(b)
	if strings.TrimSpace(notes) == "" {
		return "", core.NewError(core.ErrorUsage, "release notes file must not be empty")
	}
	return notes, nil
}

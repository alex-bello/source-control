package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"git.dageniusal.top/operator/source-control/go/internal/core"
	"github.com/spf13/cobra"
)

type scopedLabelLister interface {
	ListScopedLabels(context.Context, string, string, string) ([]core.Label, error)
}

func preflightIssueLabels(ctx context.Context, lister scopedLabelLister, owner, repo string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	labels, err := lister.ListScopedLabels(ctx, owner, repo, "all")
	if err != nil {
		return fmt.Errorf("could not resolve assignable labels")
	}
	for _, name := range names {
		matches := 0
		for _, label := range labels {
			if label.Name == name || label.ID == name {
				matches++
			}
		}
		if matches == 0 {
			return fmt.Errorf("label %q was not found", name)
		}
		if matches > 1 {
			return fmt.Errorf("label %q is ambiguous", name)
		}
	}
	return nil
}

func addIssueCommands(root *cobra.Command, redactor *core.Redactor, store core.CredentialStore) {
	var provider, host, repo, state, bodyFile string
	var labels []string
	group := &cobra.Command{Use: "issue", Short: "Issue operations"}
	setup := func(c *cobra.Command) {
		c.Flags().StringVar(&provider, "provider", "", "github or forgejo")
		c.Flags().StringVar(&host, "host", "", "provider host")
		c.Flags().StringVar(&repo, "repo", "", "OWNER/NAME")
		_ = c.MarkFlagRequired("repo")
	}
	get := func(cmd *cobra.Command, args []string) (int64, error) {
		if len(args) != 1 {
			return 0, core.NewError(core.ErrorUsage, "issue number is required")
		}
		n, e := strconv.ParseInt(args[0], 10, 64)
		if e != nil || n < 1 {
			return 0, core.NewError(core.ErrorUsage, "issue number must be positive")
		}
		return n, nil
	}
	with := func(cmd *cobra.Command, fn func(core.IssueOperationsV1, core.ProviderID, string, string) error) error {
		return withProvider(cmd, provider, host, repo, store, redactor, func(p core.OperationsV1, id core.ProviderID, o, r string) error {
			ops, ok := p.(core.IssueOperationsV1)
			if !ok {
				return core.NewError(core.ErrorUnsupported, "issue operations are unavailable")
			}
			return fn(ops, id, o, r)
		})
	}
	list := &cobra.Command{Use: "list", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if state != "open" && state != "closed" && state != "all" {
			return core.NewError(core.ErrorUsage, "--state must be open, closed, or all")
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			items, e := p.ListIssues(cmd.Context(), o, r, core.IssueFilter{State: state, Limit: 100})
			if e != nil {
				return core.NewError(core.ErrorNative, "issue list failed")
			}
			if len(labels) > 0 {
				filtered := items[:0]
				for _, item := range items {
					match := false
					for _, want := range labels {
						for _, got := range item.Labels {
							if got == want {
								match = true
								break
							}
						}
						if match {
							break
						}
					}
					if match {
						filtered = append(filtered, item)
					}
				}
				items = filtered
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "issue.list", "repository": repo, "items": items})
		})
	}}
	setup(list)
	list.Flags().StringVar(&state, "state", "open", "open, closed, or all")
	list.Flags().StringArrayVar(&labels, "label", nil, "label name")
	view := &cobra.Command{Use: "view NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			v, e := p.GetIssue(cmd.Context(), o, r, n)
			if e != nil {
				return core.NewError(core.ErrorNative, "issue view failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "issue.view", "repository": repo, "item": v})
		})
	}}
	setup(view)
	comments := &cobra.Command{Use: "comments NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			items, e := p.ListIssueComments(cmd.Context(), o, r, n, core.IssueFilter{Limit: 100})
			if e != nil {
				return core.NewError(core.ErrorNative, "issue comments failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "issue.comments", "repository": repo, "number": n, "items": items})
		})
	}}
	setup(comments)
	create := &cobra.Command{Use: "create", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		var b []byte
		var e error
		if bodyFile != "" {
			b, e = os.ReadFile(bodyFile)
		}
		if e != nil {
			return core.NewError(core.ErrorMissing, "could not read issue body file")
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			v, e := p.CreateIssue(cmd.Context(), o, r, core.IssueInput{Title: cmd.Flag("title").Value.String(), Body: string(b), Labels: labels})
			if e != nil {
				return core.NewError(core.ErrorNative, "issue creation failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "issue.create", "repository": repo, "number": v.Number, "success": true, "url": v.URL})
		})
	}}
	setup(create)
	create.Flags().StringVar(&bodyFile, "body-file", "", "issue body file")
	_ = create.MarkFlagRequired("body-file")
	create.Flags().String("title", "", "issue title")
	_ = create.MarkFlagRequired("title")
	create.Flags().StringArrayVar(&labels, "label", nil, "label name")
	edit := &cobra.Command{Use: "edit NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		var b []byte
		var readErr error
		if bodyFile != "" {
			b, readErr = os.ReadFile(bodyFile)
		}
		if readErr != nil {
			return core.NewError(core.ErrorMissing, "could not read issue body file")
		}
		if strings.Contains(string(b), "[redacted]") && !cmd.Flag("allow-redacted").Changed {
			return core.NewError(core.ErrorUsage, "refusing to write redaction marker")
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			adds, _ := cmd.Flags().GetStringArray("add-label")
			removes, _ := cmd.Flags().GetStringArray("remove-label")
			if len(adds) > 0 {
				lister, ok := any(p).(scopedLabelLister)
				if !ok {
					return core.NewError(core.ErrorUnsupported, "scoped label listing is unavailable")
				}
				if e := preflightIssueLabels(cmd.Context(), lister, o, r, adds); e != nil {
					return core.NewError(core.ErrorNormalize, "%s", e.Error())
				}
			}
			if bodyFile != "" {
				if _, e := p.EditIssue(cmd.Context(), o, r, n, core.IssueInput{Body: string(b), HasBody: true}); e != nil {
					return core.NewError(core.ErrorNative, "issue edit failed")
				}
			}
			for _, name := range adds {
				if e := p.AddIssueLabel(cmd.Context(), o, r, n, name); e != nil {
					return core.NewError(core.ErrorNative, "issue label addition failed")
				}
			}
			for _, name := range removes {
				if e := p.RemoveIssueLabel(cmd.Context(), o, r, n, name); e != nil {
					return core.NewError(core.ErrorNative, "issue label removal failed")
				}
			}
			updated, e := p.GetIssue(cmd.Context(), o, r, n)
			if e != nil {
				return core.NewError(core.ErrorNative, "issue edit could not be verified")
			}
			result := map[string]any{"provider": id, "operation": "issue.edit", "repository": repo, "number": n, "success": true}
			if updated.URL != "" {
				result["url"] = updated.URL
			}
			return writeJSON(cmd.OutOrStdout(), result)
		})
	}}
	setup(edit)
	edit.Flags().StringVar(&bodyFile, "body-file", "", "replacement issue body file")
	edit.Flags().Bool("allow-redacted", false, "allow intentional marker")
	edit.Flags().StringArray("add-label", nil, "label name")
	edit.Flags().StringArray("remove-label", nil, "label name")
	closeCmd := &cobra.Command{Use: "close NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			updated, e := p.SetIssueState(cmd.Context(), o, r, n, "closed")
			if e != nil {
				return core.NewError(core.ErrorNative, "issue close failed")
			}
			result := map[string]any{"provider": id, "operation": "issue.close", "repository": repo, "number": n, "success": true}
			if updated.URL != "" {
				result["url"] = updated.URL
			}
			return writeJSON(cmd.OutOrStdout(), result)
		})
	}}
	setup(closeCmd)
	remove := &cobra.Command{Use: "remove-label NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		id := cmd.Flag("id").Value.String()
		if id == "" {
			return core.NewError(core.ErrorUsage, "--id is required")
		}
		return with(cmd, func(p core.IssueOperationsV1, provider core.ProviderID, o, r string) error {
			if e := p.RemoveIssueLabel(cmd.Context(), o, r, n, id); e != nil {
				return core.NewError(core.ErrorNative, "issue label removal failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": provider, "operation": "issue.remove-label", "repository": repo, "issue_number": n, "label_id": id, "success": true})
		})
	}}
	setup(remove)
	remove.Flags().String("id", "", "label id")
	_ = remove.MarkFlagRequired("id")
	comment := &cobra.Command{Use: "comment NUMBER", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		n, e := get(cmd, args)
		if e != nil {
			return e
		}
		b, e := os.ReadFile(bodyFile)
		if e != nil {
			return core.NewError(core.ErrorMissing, "could not read issue comment body file")
		}
		if strings.Contains(string(b), "[redacted]") && !cmd.Flag("allow-redacted").Changed {
			return core.NewError(core.ErrorUsage, "refusing to write redaction marker")
		}
		return with(cmd, func(p core.IssueOperationsV1, id core.ProviderID, o, r string) error {
			v, e := p.CreateIssueComment(cmd.Context(), o, r, n, string(b))
			if e != nil {
				return core.NewError(core.ErrorNative, "issue comment failed")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"provider": id, "operation": "issue.comment", "repository": repo, "number": n, "success": true, "url": v.URL})
		})
	}}
	setup(comment)
	comment.Flags().StringVar(&bodyFile, "body-file", "", "comment body file")
	_ = comment.MarkFlagRequired("body-file")
	comment.Flags().Bool("allow-redacted", false, "allow intentional marker")
	group.AddCommand(list, view, comments, create, edit, remove, closeCmd, comment)
	root.AddCommand(group)
	_ = fmt.Sprintf("%s", provider)
}

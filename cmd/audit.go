package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/audit"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func newAuditCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "View the audit log",
		Long:  "See who changed what on your account and when. Only actions that change something are recorded.",
		Example: `  rumpty audit ls
  rumpty audit ls --action vm.create --from 2026-12-01
  rumpty audit get 01a26bcb-5848-71d2-bf89-fed6bf835f9a`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty audit")
			}
			return cmd.Help()
		},
	}

	cmd.AddCommand(newAuditLsCmd(rt), newAuditGetCmd(rt))
	return cmd
}

func newAuditLsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	opts := audit.Options{}
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List recent audit log entries",
		Long: `List recent audit log entries, newest first, with the time, who acted, what they did, what it touched, whether it worked, how the request was made and details such as the plan or image. Use rumpty audit get with an entry's UID to see all of it.

A long-running action such as creating a VM is recorded twice: once with status "requested" when it is accepted, and again when it succeeds or fails.

By default this is your own activity across all workspaces. With --trail it is every member's activity in the workspace chosen with --ws, which needs the owner or admin role.

--from and --to take a date such as 2026-12-01 (UTC) or a full time such as 2026-12-01T09:30:00Z. A --to date includes that whole day.`,
		Example: `  rumpty audit ls
  rumpty audit ls --action vm.create
  rumpty audit ls --action vm.create.failed --from 2026-12-01 --to 2026-12-07
  rumpty audit ls --resource-type ssh_key --limit 50
  rumpty audit ls --page 2
  rumpty audit ls --trail --ws my-team -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if opts.Trail {
				err = rt.Config.ValidateForSSH()
			} else {
				err = rt.Config.ValidateForAuth()
			}
			if err != nil {
				return config.NewUsageError("%v", err)
			}
			return audit.Ls(cmd.Context(), rt, &opts, format)
		},
	}
	cmd.Flags().StringVar(&opts.Action, "action", "", "Only this action, such as vm.create; add .requested, .success or .failed to match one outcome")
	cmd.Flags().StringVar(&opts.ResourceType, "resource-type", "", "Only entries about this resource type, such as vm or ssh_key")
	cmd.Flags().StringVar(&opts.From, "from", "", "Only entries at or after this date or time")
	cmd.Flags().StringVar(&opts.To, "to", "", "Only entries at or before this date or time")
	cmd.Flags().IntVar(&opts.Limit, "limit", audit.DefaultLimit, "Most entries to show (1-200)")
	cmd.Flags().IntVar(&opts.Page, "page", 1, "Page of results to show, counting from 1, with --limit entries per page")
	cmd.Flags().BoolVar(&opts.Trail, "trail", false, "Show every member's entries in the workspace (owner or admin only)")
	addOutputFlag(cmd, &output)
	return cmd
}

func newAuditGetCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var trail bool
	cmd := &cobra.Command{
		Use:   "get <uid>",
		Short: "Show one audit log entry",
		Long: `Show every field of one audit log entry, including its metadata. Find the UID in the last column of rumpty audit ls.

With --trail it looks the entry up in the trail of the workspace chosen with --ws, which needs the owner or admin role.`,
		Example: `  rumpty audit get 01a26bcb-5848-71d2-bf89-fed6bf835f9a
  rumpty audit get 01a26bcb-5848-71d2-bf89-fed6bf835f9a --trail --ws my-team -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if trail {
				err = rt.Config.ValidateForSSH()
			} else {
				err = rt.Config.ValidateForAuth()
			}
			if err != nil {
				return config.NewUsageError("%v", err)
			}
			return audit.Get(cmd.Context(), rt, args[0], trail, format)
		},
	}
	cmd.Flags().BoolVar(&trail, "trail", false, "Look in the workspace's trail (owner or admin only)")
	addOutputFlag(cmd, &output)
	return cmd
}

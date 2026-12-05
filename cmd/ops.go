package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/ops"
)

func newOpsCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ops",
		Short: "See background operations (VM starts, deletes, domain changes)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty ops")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newOpsListCmd(rt), newOpsGetCmd(rt))
	return cmd
}

func newOpsListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var limit int
	cmd := &cobra.Command{
		Use:     "ls",
		Short:   "List recent operations, newest first",
		Example: "  rumpty ops ls --ws acme\n  rumpty ops ls --limit 50 -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if limit < 1 {
				return config.NewUsageError("--limit must be at least 1")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return ops.List(cmd.Context(), rt, limit, format)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "Most operations to show")
	addOutputFlag(cmd, &output)
	return cmd
}

func newOpsGetCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "get <id>",
		Short:   "Show one operation",
		Example: "  rumpty ops get 01a2...",
		Args:    exactArgs(1, "missing operation ID"),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return ops.Get(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

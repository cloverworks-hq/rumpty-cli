package commands

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

func newVMsCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "vm",
		Aliases: []string{"vms"},
		Short:   "Manage workspace VMs",
		Long:    "List and manage virtual machines in the configured Rumpty workspace.",
		Example: `  rumpty vm ls --ws production-team-019e2b95
  rumpty vm stop test-vm7 --ws production-team-019e2b95
  rumpty vm start test-vm7
  rumpty vm reboot test-vm7
  rumpty vm delete test-vm
  rumpty vm expose ls test-vm8 --ws production-team-019e2b95
  rumpty vm snapshot ls test-vm8`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty vm")
			}
			return cmd.Help()
		},
	}

	cmd.AddCommand(
		newVMListCmd(rt),
		newVMGetCmd(rt),
		newVMCreateCmd(rt),
		newVMLifecycleCmd(rt, "start", "Start a stopped VM", vm.Start),
		newVMLifecycleCmd(rt, "stop", "Stop a running VM", vm.Stop),
		newVMLifecycleCmd(rt, "reboot", "Reboot a VM", vm.Reboot),
		newVMDeleteCmd(rt),
		newVMExposeCmd(rt),
		newVMSnapshotCmd(rt),
	)

	return cmd
}

func newVMExposeCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "expose",
		Short:   "Manage exposed VM services",
		Example: `  rumpty vm expose ls test-vm8 --ws production-team-019e2b95`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty vm expose")
			}
			return cmd.Help()
		},
	}

	cmd.AddCommand(newVMExposeListCmd(rt))
	return cmd
}

func newVMExposeListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "ls <vm>",
		Short: "List exposed URLs for a VM",
		Example: `  rumpty vm expose ls test-vm8 --ws production-team-019e2b95
  rumpty vm expose ls test-vm8 -o json`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.ListApps(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newVMSnapshotCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "snapshot",
		Short:   "Manage a VM's snapshots",
		Example: `  rumpty vm snapshot ls test-vm8 --ws production-team-019e2b95`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty vm snapshot")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newVMSnapshotListCmd(rt), newVMSnapshotDeleteCmd(rt))
	return cmd
}

func newVMSnapshotDeleteCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <vm> <snapshot>",
		Short: "Delete a VM snapshot (asks for confirmation first)",
		Long: `Delete one of a VM's snapshots, given by its name, slug or uid.

It asks for confirmation; --yes skips it, and without a terminal --yes is required.`,
		Example: `  rumpty vm snapshot rm test-vm8 before-upgrade --ws production-team-019e2b95
  rumpty vm snapshot rm test-vm8 before-upgrade --yes`,
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.DeleteSnapshot(cmd.Context(), rt, args[0], args[1], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

func newVMSnapshotListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "ls <vm>",
		Short: "List a VM's snapshots, newest first",
		Example: `  rumpty vm snapshot ls test-vm8 --ws production-team-019e2b95
  rumpty vm snapshot ls test-vm8 -o json`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.ListSnapshots(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newVMGetCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "get <vm>",
		Short: "Show a VM's plan, image, status, zone, IP and exposed apps",
		Example: `  rumpty vm get test-vm8 --ws production-team-019e2b95
  rumpty vm get test-vm8 -o json`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.Get(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newVMListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List VMs in the workspace",
		Example: `  rumpty vm ls
  rumpty vm ls --ws production-team-019e2b95
  rumpty vm ls -o json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.List(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newVMDeleteCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <vm>",
		Short: "Delete a VM (asks you to type its name first)",
		Example: `  rumpty vm delete test-vm --ws production-team-019e2b95
  rumpty vm delete test-vm --yes`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.Delete(cmd.Context(), rt, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

func newVMLifecycleCmd(rt *app.Runtime, use, short string, run func(context.Context, *app.Runtime, string) error) *cobra.Command {
	return &cobra.Command{
		Use:               use + " <vm>",
		Short:             short,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return run(cmd.Context(), rt, args[0])
		},
	}
}

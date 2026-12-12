package commands

import (
	"context"
	"strings"
	"unicode/utf8"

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
		newVMMetricsCmd(rt),
		newVMCreateCmd(rt),
		newVMLifecycleCmd(rt, "start", "Start a stopped VM", vm.Start),
		newVMLifecycleCmd(rt, "stop", "Stop a running VM", vm.Stop),
		newVMLifecycleCmd(rt, "reboot", "Reboot a VM", vm.Reboot),
		newVMDeleteCmd(rt),
		newVMResizeCmd(rt),
		newVMExposeCmd(rt),
		newVMDomainCmd(rt),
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
	cmd.AddCommand(newVMSnapshotListCmd(rt), newVMSnapshotCreateCmd(rt), newVMSnapshotDeleteCmd(rt), newVMSnapshotRestoreCmd(rt))
	return cmd
}

func newVMSnapshotCreateCmd(rt *app.Runtime) *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:               "create <vm>",
		Short:             "Take a snapshot of a VM and wait for it to finish",
		Example:           "  rumpty vm snapshot create test-vm8 --name before-upgrade --ws production-team-019e2b95",
		Args:              exactArgs(1, "missing VM name"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			snapshotName := strings.TrimSpace(name)
			if cmd.Flags().Changed("name") && snapshotName == "" {
				return config.NewUsageError("--name must not be empty")
			}
			if utf8.RuneCountInString(snapshotName) > 100 {
				return config.NewUsageError("--name must be at most 100 characters")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.CreateSnapshot(cmd.Context(), rt, args[0], snapshotName)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Snapshot name (defaults to a UTC timestamped name)")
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

func newVMSnapshotRestoreCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "restore <vm> <snapshot>",
		Short: "Restore a VM from a snapshot and wait for it to finish",
		Long: `Restore a VM in place from a snapshot given by name, slug or UID.
Changes made to the VM's disk after the snapshot will be lost.
Without a terminal, --yes is required.`,
		Example:           "  rumpty vm snapshot restore web before-upgrade --ws acme",
		Args:              exactArgs(2, "need a VM name and a snapshot"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			snapshotRef := strings.TrimSpace(args[1])
			if snapshotRef == "" {
				return config.NewUsageError("snapshot name, slug or UID is required")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.RestoreSnapshot(cmd.Context(), rt, args[0], snapshotRef, yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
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

func newVMMetricsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:               "metrics <vm>",
		Short:             "Show a VM's latest CPU, memory, disk and network usage",
		Example:           "  rumpty vm metrics web-1 --ws acme -o json",
		Args:              exactArgs(1, "missing VM name"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.Metrics(cmd.Context(), rt, args[0], format)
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

func newVMResizeCmd(rt *app.Runtime) *cobra.Command {
	var plan string
	var yes bool
	cmd := &cobra.Command{
		Use:   "resize <vm> --plan <plan>",
		Short: "Move a VM to another plan",
		Long: `Move a VM to another compute plan from ` + "`rumpty plans`" + `.

A running VM restarts with the new CPU and memory; a stopped VM gets them on its next start. Billing switches to the new plan's rate straight away. The disk only grows: a plan with a smaller disk than the VM already has is refused. Ephemeral VMs can only move between ephemeral plans, and persistent VMs between persistent plans.

Without --yes it asks you to confirm, and without a terminal it refuses.`,
		Example: `  rumpty vm resize web-1 --plan medium --ws acme
  rumpty vm resize web-1 --plan medium --yes`,
		Args:              exactArgs(1, "missing VM name"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.Resize(cmd.Context(), rt, args[0], plan, yes)
		},
	}
	cmd.Flags().StringVar(&plan, "plan", "", "Plan to move to (see rumpty plans)")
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

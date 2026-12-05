package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
)

func newDBCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "db",
		Short: "Manage workspace databases",
		Long:  "Show and manage managed databases in the configured Rumpty workspace.",
		Example: `  rumpty db info prod-db --show-password
  rumpty db rm prod-db --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty db")
			}
			return cmd.Help()
		},
	}

	cmd.AddCommand(newDBDeleteCmd(rt))
	cmd.AddCommand(newDBInfoCmd(rt))
	cmd.AddCommand(newDBSnapshotCmd(rt))
	return cmd
}

func newDBDeleteCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <db>",
		Short: "Delete a database",
		Example: `  rumpty db rm prod-db
  rumpty db rm prod-db --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.Delete(cmd.Context(), rt, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

func newDBInfoCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var showPassword bool
	cmd := &cobra.Command{
		Use:   "info <db>",
		Short: "Show a database and its connection details",
		Example: `  rumpty db info prod-db
  rumpty db info prod-db --show-password
  rumpty db info prod-db -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return db.Info(cmd.Context(), rt, args[0], showPassword, format)
		},
	}
	cmd.Flags().BoolVar(&showPassword, "show-password", false, "Include the password and connection strings")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDBSnapshotCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "List and take database snapshots",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty db snapshot")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newDBSnapshotListCmd(rt), newDBSnapshotCreateCmd(rt), newDBSnapshotRestoreCmd(rt))
	return cmd
}

func newDBSnapshotListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "ls <db>",
		Short:   "List a database's snapshots",
		Example: "  rumpty db snapshot ls prod-db\n  rumpty db snapshot ls prod-db -o json",
		Args:    exactArgs(1, "missing database name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.ListSnapshots(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newDBSnapshotCreateCmd(rt *app.Runtime) *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:     "create <db>",
		Short:   "Take a snapshot of a database and wait until it is ready",
		Example: "  rumpty db snapshot create prod-db\n  rumpty db snapshot create prod-db --name before-migration",
		Args:    exactArgs(1, "missing database name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(name) > 100 {
				return config.NewUsageError("--name must be 100 characters or fewer")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.CreateSnapshot(cmd.Context(), rt, args[0], name)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Snapshot name (default <db>-YYYYMMDD-HHMM)")
	return cmd
}

func newDBSnapshotRestoreCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "restore <db> <snapshot>",
		Short:   "Restore a database from a snapshot (replaces its current data)",
		Example: "  rumpty db snapshot restore prod-db before-migration\n  rumpty db snapshot restore prod-db before-migration --yes",
		Args:    exactArgs(2, "need a database name and a snapshot"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.RestoreSnapshot(cmd.Context(), rt, args[0], args[1], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

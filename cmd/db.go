package commands

import (
	"strings"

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

	cmd.AddCommand(newDBListCmd(rt))
	cmd.AddCommand(newDBCreateCmd(rt))
	cmd.AddCommand(newDBPlansCmd(rt))
	cmd.AddCommand(newDBVersionsCmd(rt))
	cmd.AddCommand(newDBDeleteCmd(rt))
	cmd.AddCommand(newDBInfoCmd(rt))
	cmd.AddCommand(newDBQueryCmd(rt))
	cmd.AddCommand(newDBRotatePasswordCmd(rt))
	cmd.AddCommand(newDBResizeCmd(rt))
	cmd.AddCommand(newDBSnapshotCmd(rt))
	return cmd
}

func newDBListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "List databases",
		Example: `  rumpty db ls --ws production-team
  rumpty db ls -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.List(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newDBCreateCmd(rt *app.Runtime) *cobra.Command {
	var engine, version, plan, snapshot string
	var public bool
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a database",
		Long:  "Create a database. Run `rumpty db versions` and `rumpty db plans --engine <engine>` to see the values --version and --plan take.",
		Example: `  rumpty db create dev-db --engine postgres --version 17 --plan database-seed-olas-closet
  rumpty db create cache --engine redis  --version 8.1 --plan database-redis-playground-olas-closet`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.Create(cmd.Context(), rt, args[0], engine, version, plan, snapshot, public)
		},
	}
	cmd.Flags().StringVar(&engine, "engine", "", "Database engine (postgres, mysql, redis)")
	cmd.Flags().StringVar(&version, "version", "", "Engine version (see rumpty db versions)")
	cmd.Flags().StringVar(&plan, "plan", "", "Plan slug (see rumpty db plans)")
	cmd.Flags().StringVar(&snapshot, "snapshot", "", "Create from a database snapshot UID")
	cmd.Flags().BoolVar(&public, "public", false, "Grant a MySQL or Redis database a public hostname and port")
	return cmd
}

func newDBPlansCmd(rt *app.Runtime) *cobra.Command {
	var output, engine string
	cmd := &cobra.Command{
		Use:   "plans",
		Short: "List database plans with their size and monthly price",
		Long: "List database plans with their size and monthly price. Plans are per engine and zone: " +
			"pass a value from the PLAN column to `rumpty db create --plan` with the same --engine.",
		Example: `  rumpty db plans
  rumpty db plans --engine postgres
  rumpty db plans -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return db.Plans(cmd.Context(), rt, engine, format)
		},
	}
	addEngineFlag(cmd, &engine)
	addOutputFlag(cmd, &output)
	return cmd
}

func newDBVersionsCmd(rt *app.Runtime) *cobra.Command {
	var output, engine string
	cmd := &cobra.Command{
		Use:   "versions",
		Short: "List the engine versions databases can be created with",
		Long: "List the engine versions databases can be created with. " +
			"Pass the ENGINE and VERSION columns to `rumpty db create --engine <engine> --version <version>`. The redis engine runs Valkey, a Redis-compatible server.",
		Example: `  rumpty db versions
  rumpty db versions --engine mysql
  rumpty db versions -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return db.Versions(cmd.Context(), rt, engine, format)
		},
	}
	addEngineFlag(cmd, &engine)
	addOutputFlag(cmd, &output)
	return cmd
}

func addEngineFlag(cmd *cobra.Command, value *string) {
	cmd.Flags().StringVar(value, "engine", "", "Only show this engine ("+strings.Join(db.Engines, ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("engine", cobra.FixedCompletions(db.Engines, cobra.ShellCompDirectiveNoFileComp))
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

func newDBQueryCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var redisDB int
	cmd := &cobra.Command{
		Use:   "query <db> <statement>",
		Short: "Run a read-only query and print the result as a table",
		Long: `Run one read-only statement against a database and print the result as a table.

For PostgreSQL and MySQL the statement is one SQL statement. For Redis it is one command line, such as "GET greeting". Writes are refused by the server, a statement may take at most 15 seconds, and at most 500 rows come back. A result that was cut off says so.

This needs a role that can read secrets (owner, admin or developer).`,
		Example: `  rumpty db query prod-db "SELECT id, total_cents FROM orders ORDER BY created_at DESC LIMIT 5"
  rumpty db query prod-db "SELECT count(*) FROM users" -o json
  rumpty db query cache "GET greeting" --redis-db 2`,
		Args: exactArgs(2, "need a database name and a query"),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.Query(cmd.Context(), rt, args[0], args[1], redisDB, format)
		},
	}
	cmd.Flags().IntVar(&redisDB, "redis-db", 0, "Redis logical database, 0 to 15 (ignored for SQL databases)")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDBResizeCmd(rt *app.Runtime) *cobra.Command {
	var plan string
	var yes bool
	cmd := &cobra.Command{
		Use:   "resize <db> --plan <plan>",
		Short: "Move a database to another plan",
		Long: `Move a database to another plan of the same engine. The plan is a plan name such as Seed, or its full slug.

The database restarts briefly with the new CPU and memory, and billing switches to the new plan's rate straight away. Storage only grows: a plan with less storage than the database already has is refused.

Without --yes it asks you to confirm, and without a terminal it refuses.`,
		Example: `  rumpty db resize prod-db --plan Seed
  rumpty db resize prod-db --plan database-seed-lag-1 --yes`,
		Args: exactArgs(1, "missing database name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.Resize(cmd.Context(), rt, args[0], plan, yes)
		},
	}
	cmd.Flags().StringVar(&plan, "plan", "", "Plan to move to: a name such as Seed, or its slug")
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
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

func newDBRotatePasswordCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rotate-password <db>",
		Short: "Rotate a database password and print the new one",
		Example: `  rumpty db rotate-password prod-db
  rumpty db rotate-password prod-db --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return db.RotatePassword(cmd.Context(), rt, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

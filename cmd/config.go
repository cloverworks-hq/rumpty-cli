package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/deploy"
)

func newConfigCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Check and create rumpty.toml, the deploy settings file",
		Example: `  rumpty config validate
  rumpty config pull --deployment my-app`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty config")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newConfigValidateCmd(rt), newConfigPullCmd(rt))
	return cmd
}

func newConfigValidateCmd(rt *app.Runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "validate [path]",
		Short: "Check a rumpty.toml without deploying",
		Long: `Check rumpty.toml in a folder (the current one by default), or a file given by its path, and list every problem with its line.
It works offline and needs no login. It exits 1 when the file has problems.`,
		Example: `  rumpty config validate
  rumpty config validate ./api
  rumpty config validate ./api/rumpty.toml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return deploy.ValidateToml(rt.ErrOut(), path)
		},
	}
}

func newConfigPullCmd(rt *app.Runtime) *cobra.Command {
	var opts deploy.PullOptions
	cmd := &cobra.Command{
		Use:   "pull [path|-]",
		Short: "Write rumpty.toml from a deployment's current settings",
		Long: `Write rumpty.toml into a folder (the current one by default) from the settings of the deployment the folder is linked to, or of --deployment.
Only settings that differ from the defaults are written. Secrets are never written; plain environment variables are written only with --include-env.
An existing rumpty.toml is kept unless --force is given. Pass - to print the file instead of writing it.`,
		Example: `  rumpty config pull
  rumpty config pull ./api --deployment my-api --ws acme
  rumpty config pull - --include-env`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return deploy.Pull(cmd.Context(), rt, path, opts)
		},
	}
	cmd.Flags().StringVar(&opts.Deployment, "deployment", "", "Deployment to pull from (name, slug or uid) instead of the linked one")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Replace an existing rumpty.toml")
	cmd.Flags().BoolVar(&opts.IncludeEnv, "include-env", false, "Also write the plain (non-secret) environment variables")
	return cmd
}

func newInitCmd(rt *app.Runtime) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init [path]",
		Short: "Write a starter rumpty.toml",
		Long: `Write a starter rumpty.toml into a folder (the current one by default), every field as a commented-out example; the port example is the one found in the Dockerfile or package.json, if any.
An existing rumpty.toml is kept unless --force is given.`,
		Example: `  rumpty init
  rumpty init ./api --force`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return deploy.Init(rt.ErrOut(), path, force)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Replace an existing rumpty.toml")
	return cmd
}

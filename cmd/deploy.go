package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/deploy"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
)

func newDeployCmd(rt *app.Runtime) *cobra.Command {
	opts := &deploy.FolderOptions{}
	cmd := &cobra.Command{
		Use:   "deploy [path]",
		Short: "Deploy a folder, and inspect your deployments",
		Long: `Deploy a local folder (the current one by default) to RumptyCloud, no git push needed.
The first deploy asks for a name, workspace, plan and port (Enter keeps the default), creates the app and links the folder to it in .rumpty/project.json. Later deploys from the folder go to the same app without asking.
Files matched by .rumptyignore are left out; without one, .gitignore files are used (gitignore syntax: wildcards, **, a leading / to anchor, a trailing / for folders, ! to re-include). .git, node_modules and .rumpty are always left out.
Files that look like secrets (.env, *.pem, *.key, SSH keys, .aws/credentials, an .npmrc with a token) stop the deploy unless you leave them out or pass --include-secrets.
A rumpty.toml at the top of the folder is checked before anything is uploaded; its settings and plain environment variables are saved on the deployment before it builds. A new deployment takes its port from the file instead of asking.
A folder named like a subcommand, such as logs, is deployed with ./logs.`,
		Example: `  rumpty deploy
  rumpty deploy ./api --name api --plan deploy-tiny --port 3000
  rumpty deploy --dry-run
  rumpty deploy --logs
  rumpty deploy diff
  rumpty deploy --yes --json
  rumpty deploy ls
  rumpty deploy logs my-app
  rumpty deploy rm my-app`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.Logs && opts.Detach {
				return config.NewUsageError("--logs and --detach can't be combined")
			}
			path, err := deployFolderArg(cmd, args)
			if err != nil {
				return err
			}
			return deploy.Folder(cmd.Context(), rt, path, opts)
		},
	}
	cmd.SuggestionsMinimumDistance = 2
	f := cmd.Flags()
	f.StringVar(&opts.Name, "name", "", "Name for a new deployment (default: the folder's name)")
	f.StringVar(&opts.Plan, "plan", "", "Plan for a new deployment (default: the free plan if there is one, else the cheapest); required without a terminal")
	f.IntVar(&opts.Port, "port", 0, "Port the app listens on (default: found in the Dockerfile or package.json, else 8080)")
	f.StringVar(&opts.Deployment, "deployment", "", "Deploy to this existing deployment (name, slug or uid) instead of the linked one")
	f.StringVar(&opts.Message, "message", "", "Note saved with the run, shown by rumpty deploy runs")
	f.BoolVarP(&opts.Yes, "yes", "y", false, "Accept the defaults instead of asking")
	f.BoolVar(&opts.DryRun, "dry-run", false, "List the files that would be uploaded and what rumpty.toml would change, without uploading or changing anything")
	f.BoolVar(&opts.JSON, "json", false, "Print the result as JSON")
	f.BoolVar(&opts.Detach, "detach", false, "Return once the deploy has started instead of following the build")
	f.BoolVar(&opts.IncludeSecrets, "include-secrets", false, "Upload files that look like secrets")
	f.BoolVar(&opts.Logs, "logs", false, "Stream the full build log instead of the build's progress")
	cmd.AddCommand(newDeployDiffCmd(rt), newDeployLsCmd(rt), newDeployGetCmd(rt), newDeployRunsCmd(rt), newDeployLogsCmd(rt), newDeployEnvCmd(rt), newDeployRedeployCmd(rt), newDeployRollbackCmd(rt), newDeployRestartCmd(rt), newDeployDeleteCmd(rt))
	return cmd
}

func deployFolderArg(cmd *cobra.Command, args []string) (string, error) {
	if len(args) == 0 {
		return ".", deploy.CheckWorkingFolder()
	}
	path := args[0]
	err := deploy.CheckFolder(path)
	if !errors.Is(err, deploy.ErrNotAFolder) {
		return path, err
	}
	if suggestions := cmd.SuggestionsFor(path); len(suggestions) > 0 {
		return "", config.NewUsageError("%v; did you mean rumpty deploy %s?", err, suggestions[0])
	}
	return "", config.NewUsageError("%v", err)
}

func newDeployDiffCmd(rt *app.Runtime) *cobra.Command {
	opts := &deploy.DiffOptions{}
	cmd := &cobra.Command{
		Use:   "diff [path]",
		Short: "Show what a deploy of a folder would change",
		Long: `Compare the files rumpty deploy would upload from a folder (the current one by default) with the source of its deployment's live run, and show what rumpty.toml would change in the deployment's settings.
The same ignore rules and secret check as rumpty deploy apply. Reading the live source needs permission to read the deployment's secrets; without it only the rumpty.toml settings are compared. Binary files and files over 1 MiB are listed without their contents.
For an app built from a git repository it prints the live commit and, for GitHub, a compare link.
Output goes through a pager on a terminal: $RUMPTY_PAGER, else $PAGER, else less; --no-pager turns it off.
It exits 0 even when there are differences, unless --exit-code is given; then it exits 1 when there are and 2 when the comparison fails.`,
		Example: `  rumpty deploy diff
  rumpty deploy diff ./api --stat
  rumpty deploy diff --name-only
  rumpty deploy diff --deployment my-app --ws acme --json
  rumpty deploy diff --exit-code --no-pager`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.Stat && opts.NameOnly {
				return config.NewUsageError("--stat and --name-only can't be combined")
			}
			path, err := deployFolderArg(cmd, args)
			if err != nil {
				return err
			}
			err = deploy.Diff(cmd.Context(), rt, path, opts)
			var exit *cmdutil.ExitError
			if opts.ExitCode && err != nil && !errors.As(err, &exit) && !config.IsUsageError(err) {
				return &cmdutil.ExitError{Code: 2, Err: err}
			}
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Deployment, "deployment", "", "Compare with this deployment (name, slug or uid) instead of the linked one")
	f.BoolVar(&opts.Stat, "stat", false, "Show the changed files and their line counts, without the diffs")
	f.BoolVar(&opts.NameOnly, "name-only", false, "Show only the paths of changed files")
	f.BoolVar(&opts.JSON, "json", false, "Print the changed files, their status and line counts as JSON, without contents")
	f.BoolVar(&opts.ExitCode, "exit-code", false, "Exit 1 when there are differences")
	f.BoolVar(&opts.NoPager, "no-pager", false, "Write straight to the terminal instead of through a pager")
	f.BoolVar(&opts.IncludeSecrets, "include-secrets", false, "Compare files that look like secrets too, as rumpty deploy --include-secrets uploads them")
	return cmd
}

func newDeployGetCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "get <name>",
		Short: "Show a deployment's details and recent runs",
		Example: `  rumpty deploy get my-app
  rumpty deploy get my-app -o json`,
		Args: exactArgs(1, "missing deployment name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			format, err := term.ParseOutputFormat(output)
			if err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.Get(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployLsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List deployments",
		Example: `  rumpty deploy ls
  rumpty deploy ls -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			format, err := term.ParseOutputFormat(output)
			if err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.Ls(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployLogsCmd(rt *app.Runtime) *cobra.Command {
	var output, run string
	var follow, appOutput bool
	cmd := &cobra.Command{
		Use:   "logs <deployment>",
		Short: "Show a deployment's build and deploy log, or its app's output",
		Long: `Show the build and deploy log of a deployment's latest run, or of an earlier run with --run.
--follow keeps printing new lines until the run finishes, and exits 1 if it failed or was canceled. With -o json it prints one JSON object per line.
--app shows what the running app writes to stdout and stderr (the last 100 lines, then new ones) until Ctrl-C.
The deployment can be given by name, slug or uid.`,
		Example: `  rumpty deploy logs my-app
  rumpty deploy logs my-app --follow
  rumpty deploy logs my-app --app
  rumpty deploy logs my-app --run 01a1edf7-2a97
  rumpty deploy logs my-app -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if appOutput && run != "" {
				return config.NewUsageError("--app shows the running app's output; it can't be combined with --run")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			if !appOutput && !follow {
				return deploy.Logs(cmd.Context(), rt, args[0], run, format)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if appOutput {
				err = deploy.FollowApp(ctx, rt, args[0], format)
			} else {
				err = deploy.FollowRun(ctx, rt, args[0], run, format, false)
			}
			if ctx.Err() != nil && errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	cmd.Flags().StringVar(&run, "run", "", "Run id from `rumpty deploy runs`, or its first 8+ characters (default: the latest run)")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Keep printing new lines until the run finishes")
	cmd.Flags().BoolVar(&appOutput, "app", false, "Show the running app's output instead of the build log (until Ctrl-C)")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployRunsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "runs <deployment>",
		Short: "List a deployment's builds and deploys, newest first",
		Example: `  rumpty deploy runs my-app
  rumpty deploy runs my-app -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.Runs(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployEnvCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "env",
		Short: "List, set and remove a deployment's environment variables",
		Example: `  rumpty deploy env ls my-app
  rumpty deploy env set my-app LOG_LEVEL=debug
  rumpty deploy env set my-app --from-stdin < .env
  rumpty deploy env unset my-app LOG_LEVEL`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty deploy env")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newDeployEnvLsCmd(rt), newDeployEnvSetCmd(rt), newDeployEnvUnsetCmd(rt))
	return cmd
}

func newDeployEnvLsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var reveal bool
	cmd := &cobra.Command{
		Use:   "ls <deployment>",
		Short: "List a deployment's environment variables",
		Example: `  rumpty deploy env ls my-app
  rumpty deploy env ls my-app --reveal -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.EnvLs(cmd.Context(), rt, args[0], reveal, format)
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "Show the values instead of hiding them")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployEnvSetCmd(rt *app.Runtime) *cobra.Command {
	var fromStdin, noApply, plain bool
	cmd := &cobra.Command{
		Use:   "set <deployment> [KEY=VALUE...]",
		Short: "Set environment variables and apply them",
		Long: `Set one or more environment variables, then apply them: an app built from a repository is rebuilt, a prebuilt image is restarted.
--from-stdin reads KEY=VALUE lines (a .env file works), so secrets stay out of your shell history.
--no-apply saves the variables without applying them; use it when setting variables in several steps, then run redeploy once.
New variables are secret (hidden in the console) unless --plain is given; existing ones keep their setting.`,
		Example: `  rumpty deploy env set my-app LOG_LEVEL=debug FEATURE_X=on
  printf 'DATABASE_URL=%s\n' "$DATABASE_URL" | rumpty deploy env set my-app --from-stdin
  rumpty deploy env set my-app --from-stdin --no-apply < .env`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			var in io.Reader
			if fromStdin {
				in = rt.Streams.In
				if in == nil {
					in = os.Stdin
				}
			}
			pairs, skipped, err := deploy.ParseEnvPairs(args[1:], in)
			if len(skipped) > 0 {
				fmt.Fprintln(rt.Streams.ErrOut, "Skipped empty values: "+strings.Join(skipped, ", ")) //nolint:gosec // G705: the user's own key names, printed to their terminal
			}
			if err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.EnvSet(cmd.Context(), rt, args[0], pairs, plain, !noApply)
		},
	}
	cmd.Flags().BoolVar(&fromStdin, "from-stdin", false, "Read KEY=VALUE lines from stdin")
	cmd.Flags().BoolVar(&noApply, "no-apply", false, "Save without rebuilding or restarting")
	cmd.Flags().BoolVar(&plain, "plain", false, "Store the values as not secret, so the console shows them")
	return cmd
}

func newDeployEnvUnsetCmd(rt *app.Runtime) *cobra.Command {
	var noApply bool
	cmd := &cobra.Command{
		Use:     "unset <deployment> KEY...",
		Short:   "Remove environment variables and apply the change",
		Example: `  rumpty deploy env unset my-app LOG_LEVEL FEATURE_X`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.EnvUnset(cmd.Context(), rt, args[0], args[1:], !noApply)
		},
	}
	cmd.Flags().BoolVar(&noApply, "no-apply", false, "Remove without rebuilding or restarting")
	return cmd
}

func newDeployRedeployCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var follow, logs bool
	cmd := &cobra.Command{
		Use:   "redeploy <deployment>",
		Short: "Rebuild and deploy a deployment's branch",
		Long:  "Rebuild and deploy a deployment's branch, picking up any saved environment changes. --follow shows the build's progress and exits 1 if it fails; add --logs for the full build log.",
		Example: `  rumpty deploy redeploy my-app
  rumpty deploy redeploy my-app --follow
  rumpty deploy redeploy my-app --follow --logs`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if logs && !follow {
				return config.NewUsageError("--logs needs --follow")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			err = deploy.Redeploy(ctx, rt, args[0], follow, logs, format)
			if ctx.Err() != nil && errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Show the build's progress until it finishes")
	cmd.Flags().BoolVar(&logs, "logs", false, "With --follow, stream the full build log instead")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployRestartCmd(rt *app.Runtime) *cobra.Command {
	return &cobra.Command{
		Use:     "restart <deployment>",
		Short:   "Restart a deployment without rebuilding it",
		Example: `  rumpty deploy restart my-app`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.Restart(cmd.Context(), rt, args[0])
		},
	}
}

func newDeployRollbackCmd(rt *app.Runtime) *cobra.Command {
	var output, run string
	var yes, follow, logs bool
	cmd := &cobra.Command{
		Use:   "rollback <deployment> --run <id>",
		Short: "Deploy an earlier run again, without rebuilding",
		Long: `Deploy the image an earlier run built, without rebuilding, to go back to a version that worked.
Find the run with rumpty deploy runs. It asks for confirmation; --yes skips it, and without a terminal --yes is required.
Runs whose image has been cleaned up can't be rolled back to.`,
		Example: `  rumpty deploy runs my-app
  rumpty deploy rollback my-app --run 01a22b8f-39b5
  rumpty deploy rollback my-app --run 01a22b8f-39b5 --yes --follow`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if strings.TrimSpace(run) == "" {
				return config.NewUsageError("--run is required; see `rumpty deploy runs %s`", args[0])
			}
			if logs && !follow {
				return config.NewUsageError("--logs needs --follow")
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			// Ctrl-C at the prompt exits as usual; Rollback catches it only
			// while following the deploy.
			return deploy.Rollback(cmd.Context(), rt, args[0], run, yes, follow, logs, format)
		},
	}
	cmd.Flags().StringVar(&run, "run", "", "Run to go back to, from `rumpty deploy runs` (its id or first 8+ characters)")
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Show the deploy's progress until it finishes")
	cmd.Flags().BoolVar(&logs, "logs", false, "With --follow, stream the full deploy log instead")
	addOutputFlag(cmd, &output)
	return cmd
}

func newDeployDeleteCmd(rt *app.Runtime) *cobra.Command {
	var opts deploy.DeleteOptions
	cmd := &cobra.Command{
		Use:     "rm <deployment>",
		Aliases: []string{"delete"},
		Short:   "Delete a deployment",
		Long: `Delete a deployment, given by its name, slug or uid: its app, runs and uploaded sources are removed. This can't be undone.
It asks for confirmation; --yes skips it, and without a terminal --yes is required.
It waits until the app is torn down; --detach returns once the deletion has started.
If the current folder is linked to the deployment in .rumpty/project.json, the link is removed.`,
		Example: `  rumpty deploy rm my-app
  rumpty deploy rm my-app --yes --detach
  rumpty deploy rm my-app --yes --json`,
		Args: exactArgs(1, "missing deployment name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return deploy.Delete(cmd.Context(), rt, args[0], opts)
		},
	}
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "Skip the confirmation prompt")
	cmd.Flags().BoolVar(&opts.Detach, "detach", false, "Return once the deletion has started instead of waiting for it")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "Print the result as JSON")
	return cmd
}

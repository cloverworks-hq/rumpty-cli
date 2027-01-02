package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/kubernetes"
)

func newK8sCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "k8s",
		Short: "Manage Kubernetes clusters",
		Long:  "Manage Kubernetes clusters. Create them and fetch kubeconfigs with `rumpty k8s create` and `rumpty k8s kubeconfig`.",
		Example: `  rumpty k8s create staging
  rumpty k8s rm staging`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty k8s")
			}
			return cmd.Help()
		},
	}

	cmd.AddCommand(newK8sCreateCmd(rt))
	cmd.AddCommand(newK8sRmCmd(rt))
	cmd.AddCommand(newK8sKubeconfigCmd(rt))
	cmd.AddCommand(newK8sLsCmd(rt))
	cmd.AddCommand(newK8sGetCmd(rt))
	return cmd
}

func newK8sLsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List the workspace's Kubernetes clusters",
		Example: `  rumpty k8s ls --ws prod-team
  rumpty k8s ls --ws prod-team -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return kubernetes.List(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newK8sGetCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "get <name|uid>",
		Short: "Show one Kubernetes cluster's details",
		Example: `  rumpty k8s get staging --ws prod-team
  rumpty k8s get staging --ws prod-team -o json`,
		Args: exactArgs(1, "missing cluster name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return kubernetes.Get(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newK8sRmCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <name|uid>",
		Short: "Delete a cluster and all of its nodes",
		Long:  "Delete a Kubernetes cluster. The cluster and all of its nodes are destroyed. This cannot be undone.",
		Example: `  rumpty k8s create staging
  rumpty k8s rm staging`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return kubernetes.Rm(cmd.Context(), rt, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

func newK8sKubeconfigCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var force bool
	cmd := &cobra.Command{
		Use:   "kubeconfig <name|uid> [--output path]",
		Short: "Write a cluster's kubeconfig for kubectl",
		Long:  "Write a cluster's kubeconfig to a file so kubectl can use it. The default file is <cluster>-kubeconfig.yaml in the current directory, written with 0600 permissions. An existing file is only replaced with --force. Viewers cannot read a cluster's kubeconfig.",
		Example: `  rumpty k8s kubeconfig staging
  rumpty k8s kubeconfig staging --output ~/.kube/rumpty-staging.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return kubernetes.Kubeconfig(cmd.Context(), rt, args[0], output, force)
		},
	}
	cmd.Flags().StringVar(&output, "output", "", "Where to write the kubeconfig (default <cluster>-kubeconfig.yaml)")
	cmd.Flags().BoolVar(&force, "force", false, "Replace the output file if it already exists")
	return cmd
}

func newK8sCreateCmd(rt *app.Runtime) *cobra.Command {
	var opts kubernetes.CreateOpts
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a Kubernetes cluster",
		Long:  "Create a Kubernetes cluster and wait until it is running. Every field except the name is optional; the cluster runs in the default zone with one worker unless you set more.",
		Example: `  rumpty k8s create staging
  rumpty k8s create prod --workers 3 --control-plane-plan scale --worker-plan core`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			if cmd.Flags().Changed("workers") && (opts.Workers < 1 || opts.Workers > 3) {
				return config.NewUsageError("--workers must be between 1 and 3, got %d", opts.Workers)
			}
			return kubernetes.Create(cmd.Context(), rt, args[0], opts)
		},
	}
	cmd.Flags().StringVar(&opts.Version, "version", "", "Kubernetes version, one your workspace offers (default: the newest it offers)")
	cmd.Flags().StringVar(&opts.Image, "image", "", "Node image (default: your workspace's node image)")
	cmd.Flags().StringVar(&opts.ControlPlanePlanSlug, "control-plane-plan", "", "Compute plan for the control-plane node (default scale)")
	cmd.Flags().StringVar(&opts.WorkerPlanSlug, "worker-plan", "", "Compute plan for the worker nodes (default: the smallest plan your workspace's clusters support)")
	cmd.Flags().IntVar(&opts.Workers, "workers", 0, "Number of worker nodes (default 1, up to 3)")
	return cmd
}

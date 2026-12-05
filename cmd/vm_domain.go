package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

func newVMDomainCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "domain",
		Short: "Manage a VM's custom domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty vm domain")
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(newVMDomainListCmd(rt), newVMDomainAddCmd(rt), newVMDomainVerifyCmd(rt), newVMDomainRmCmd(rt))
	return cmd
}

func newVMDomainListCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:               "ls <vm>",
		Short:             "List custom domains and their verification status",
		Example:           "  rumpty vm domain ls web-1 --ws acme -o json",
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
			return vm.ListDomains(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newVMDomainVerifyCmd(rt *app.Runtime) *cobra.Command {
	return &cobra.Command{
		Use:               "verify <vm> <domain>",
		Short:             "Check a custom domain's DNS and put it live",
		Long:              "Check a custom domain's DNS records. When they are right, the domain goes live on the VM; when they are not, this lists the records to add.",
		Example:           "  rumpty vm domain verify web-1 app.example.com",
		Args:              exactArgs(2, "need a VM name and a domain"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.VerifyDomain(cmd.Context(), rt, args[0], args[1])
		},
	}
}

func newVMDomainRmCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:               "rm <vm> <domain>",
		Short:             "Remove a custom domain from a VM",
		Example:           "  rumpty vm domain rm web-1 app.example.com\n  rumpty vm domain rm web-1 app.example.com --yes",
		Args:              exactArgs(2, "need a VM name and a domain"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.DeleteDomain(cmd.Context(), rt, args[0], args[1], yes)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt")
	return cmd
}

func newVMDomainAddCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:               "add <vm> <domain>",
		Short:             "Add a custom domain to a VM and show the DNS records to create",
		Long:              "Add a custom domain (a subdomain, such as app.example.com) to a VM. This prints the DNS records to create; then run `rumpty vm domain verify`.",
		Example:           "  rumpty vm domain add web-1 app.example.com",
		Args:              exactArgs(2, "need a VM name and a domain"),
		ValidArgsFunction: completeVMNames(rt),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForSSH(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return vm.AddDomain(cmd.Context(), rt, args[0], args[1], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

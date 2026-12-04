package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/billing"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func newBillingCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "billing",
		Short: "Show your balance and this cycle's usage",
		Long:  "Show your wallet balance and this billing cycle's charges, then what is billable right now and your free allowances. Use `rumpty billing invoices` for past invoices.",
		Example: `  rumpty billing
  rumpty billing -o json
  rumpty billing invoices`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return config.NewUsageError("unknown command %q for %q", args[0], "rumpty billing")
			}
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return billing.Show(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)

	cmd.AddCommand(newBillingInvoicesCmd(rt))
	return cmd
}

func newBillingInvoicesCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "invoices",
		Short: "List your invoices",
		Example: `  rumpty billing invoices
  rumpty billing invoices -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return billing.List(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

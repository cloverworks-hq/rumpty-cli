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

	cmd.AddCommand(newBillingInvoicesDownloadCmd(rt))
	return cmd
}

func newBillingInvoicesDownloadCmd(rt *app.Runtime) *cobra.Command {
	var output string
	var force bool
	cmd := &cobra.Command{
		Use:   "download <invoice> [--output path]",
		Short: "Save an invoice as a PDF",
		Long: "Save an invoice as a PDF. The invoice is a number from `rumpty billing invoices`, such as INV-2026-000123, or an invoice UID. " +
			"The default file is invoice-<number>.pdf in the current directory; when --output is a folder the file is saved in it. An existing file is only replaced with --force.",
		Example: `  rumpty billing invoices download INV-2026-000123
  rumpty billing invoices download INV-2026-000123 --output ~/Documents/
  rumpty billing invoices download INV-2026-000123 --output rumpty-october.pdf --force`,
		Args: exactArgs(1, "missing invoice number; run `rumpty billing invoices` to see them"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return billing.DownloadInvoice(cmd.Context(), rt, args[0], output, force)
		},
	}
	cmd.Flags().StringVar(&output, "output", "", "File or folder to save the PDF in (default invoice-<number>.pdf)")
	cmd.Flags().BoolVar(&force, "force", false, "Replace the output file if it already exists")
	return cmd
}

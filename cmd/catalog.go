package commands

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/plans"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

func newPlansCmd(rt *app.Runtime) *cobra.Command {
	var output, kind string
	cmd := &cobra.Command{
		Use:   "plans",
		Short: "List VM, app and database plans with their size and price",
		Long: "List the plans for every kind of compute you can pay for: virtual machines (`rumpty vm create --plan`), " +
			"apps (`rumpty deploy --plan`) and databases (`rumpty db create --plan`). " +
			"Prices are shown in your billing currency at today's rate, or in USD when you are not logged in. App plans need a login.\n\n" +
			"-o json prints the VM plans, as it always has; use --type all for every kind, with prices in US cents and micros " +
			"plus display_currency and exchange_rate.",
		Example: `  rumpty plans
  rumpty plans --type db
  rumpty plans -o json
  rumpty plans --type all -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return plans.Show(cmd.Context(), rt, kind, format)
		},
	}
	cmd.Flags().StringVar(&kind, "type", "", "Show one kind: "+strings.Join(plans.Types, ", ")+" (default: all; vm with -o json)")
	_ = cmd.RegisterFlagCompletionFunc("type", cobra.FixedCompletions(plans.Types, cobra.ShellCompDirectiveNoFileComp))
	addOutputFlag(cmd, &output)
	return cmd
}

func newImagesCmd(rt *app.Runtime) *cobra.Command {
	return newCatalogCmd("images", "List the OS images VMs can boot from",
		"Pass a value from the IMAGE column to `rumpty vm create --image`.", vm.Images, rt)
}

func newZonesCmd(rt *app.Runtime) *cobra.Command {
	return newCatalogCmd("zones", "List the zones VMs can be created in",
		"Pass a value from the ZONE column to `rumpty vm create --zone`; without it the default zone is used.", vm.Zones, rt)
}

func newCatalogCmd(use, short, long string, run func(context.Context, *app.Runtime, term.OutputFormat) error, rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Long:    short + ". " + long,
		Example: "  rumpty " + use + "\n  rumpty " + use + " -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return run(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

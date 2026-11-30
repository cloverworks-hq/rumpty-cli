package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/update"
	"github.com/cloverworks-hq/rumpty-cli/internal/version"
)

func newVersionCmd(rt *app.Runtime) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show the CLI version",
		Long:  `Show the version of this CLI. With --check, also look for a newer release.`,
		Example: `  rumpty version
  rumpty version --check`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(rt.Streams.Out, "rumpty %s\n", version.String())
			if check {
				update.Report(cmd.Context(), rt.Streams.Out, rt.Streams.ErrOut, version.Version, api.UserAgent())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Check whether a newer release is available")
	return cmd
}

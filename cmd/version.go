package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/update"
	"github.com/cloverworks-hq/rumpty-cli/internal/version"
)

// versionInfo is what `rumpty version -o json` prints. The check fields are set
// only with --check: latest and update_available when it succeeds (no
// update_available for a dev build, which can't be compared), error when it
// fails, so a script can tell "no newer release" from "could not check".
type versionInfo struct {
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	Latest          string `json:"latest,omitempty"`
	UpdateAvailable *bool  `json:"update_available,omitempty"`
	Error           string `json:"error,omitempty"`
}

func newVersionCmd(rt *app.Runtime) *cobra.Command {
	var check bool
	var output string
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show the CLI version",
		Long: `Show the version of this CLI. With --check, also look for a newer release.

With -o json, print the version and commit as JSON. With --check, the JSON also
has the latest release and whether it is newer, or an error field when the check
fails. A failed check never changes the exit code.`,
		Example: `  rumpty version
  rumpty version --check
  rumpty version --check -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if format == term.OutputJSON {
				info := versionInfo{Version: version.Version, Commit: version.Commit}
				if check {
					checkLatest(cmd, &info)
				}
				return term.WriteJSON(rt.Streams.Out, info)
			}
			fmt.Fprintf(rt.Streams.Out, "rumpty %s\n", version.String())
			if check {
				update.Report(cmd.Context(), rt.Streams.Out, rt.Streams.ErrOut, version.Version, api.UserAgent())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Check whether a newer release is available")
	addOutputFlag(cmd, &output)
	return cmd
}

func checkLatest(cmd *cobra.Command, info *versionInfo) {
	latest, err := update.Latest(cmd.Context(), api.UserAgent())
	if err != nil {
		info.Error = fmt.Sprintf("could not check for a newer release: %v", err)
		return
	}
	info.Latest = strings.TrimPrefix(latest, "v")
	// A dev build can't be compared with a release, as the text output says,
	// so it has no update_available rather than a misleading false.
	if update.Comparable(info.Version) {
		available := update.Newer(latest, info.Version)
		info.UpdateAvailable = &available
	}
}

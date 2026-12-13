package commands

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
	xterm "golang.org/x/term"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/update"
	"github.com/cloverworks-hq/rumpty-cli/internal/version"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
)

func Execute() {
	streams := term.System()
	rt := &app.Runtime{
		Config:  &config.Config{},
		Streams: streams,
	}
	root := NewRoot(rt)
	notify := func() {}
	if updateCheckWanted(os.Args[1:]) && !runsVersionCmd(root, os.Args[1:]) {
		notify = update.Start(context.Background(), version.Version, streams.ErrOut, api.UserAgent())
	}
	err := root.Execute()
	notify()
	cmdutil.CheckErr(hintSavedWorkspace(rt.Config, err))
}

func hintSavedWorkspace(cfg *config.Config, err error) error {
	var apiErr *api.Error
	if cfg.WorkspaceSource() != config.WorkspaceFromSaved || !errors.As(err, &apiErr) {
		return err
	}
	if apiErr.StatusCode != http.StatusForbidden && apiErr.StatusCode != http.StatusNotFound {
		return err
	}
	if !strings.Contains(strings.ToLower(apiErr.Message), "workspace") {
		return err
	}
	hinted := *apiErr
	hinted.Action = strings.TrimSpace(apiErr.Action + "\n" + fmt.Sprintf("%s is your default workspace; pick another with rumpty workspaces use <slug>", cfg.Workspace))
	return &hinted
}

// runsVersionCmd reports whether args run `rumpty version`, which does its own
// release check when asked. Find skips over any global flags before the name.
func runsVersionCmd(root *cobra.Command, args []string) bool {
	cmd, _, err := root.Find(args)
	return err == nil && cmd.Name() == "version" && cmd.Parent() == root
}

func updateCheckWanted(args []string) bool {
	if os.Getenv(update.EnvDisable) != "" || os.Getenv("CI") != "" {
		return false
	}
	if !xterm.IsTerminal(int(os.Stderr.Fd())) { //nolint:gosec // file descriptors are small on supported platforms
		return false
	}
	if len(args) > 0 {
		switch args[0] {
		case "completion", "__complete", "__completeNoDesc":
			return false
		}
	}
	return true
}

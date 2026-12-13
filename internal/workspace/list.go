package workspace

import (
	"context"
	"fmt"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.Streams.ErrOut, "Loading workspaces")
	workspaces, err := rt.API().ListWorkspaces(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, workspaces)
	}
	if len(workspaces) == 0 {
		fmt.Fprintln(w, "No workspaces.")
		return nil
	}

	table := term.NewTable(w, "SLUG", "NAME", "CURRENT")
	for _, ws := range workspaces {
		current := ""
		if ws.Slug == rt.Config.Workspace {
			current = "*"
		}
		table.Row(term.Bold(w, ws.Slug), ws.Name, current)
	}
	if err := table.Render(); err != nil {
		return err
	}
	if len(workspaces) == 1 {
		term.Summary(w, "1 workspace")
	} else {
		term.Summary(w, fmt.Sprintf("%d workspaces", len(workspaces)), "set a default with rumpty workspaces use <slug>")
	}
	return nil
}

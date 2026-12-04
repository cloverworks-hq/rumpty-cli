package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// List prints the databases in the configured workspace.
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Loading databases")
	databases, err := rt.API().ListDatabases(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, databases)
	}
	if len(databases) == 0 {
		fmt.Fprintln(w, "No databases.")
		return nil
	}

	table := term.NewTable(w, "NAME", "ENGINE", "VERSION", "STATUS", "ZONE", "STORAGE")
	for i := range databases {
		d := &databases[i]
		status := d.DisplayStatus
		if status == "" {
			status = d.Status
		}
		version := d.Version
		if version == "" {
			version = "-"
		}
		storage := "-"
		if d.StorageGiB > 0 {
			storage = fmt.Sprintf("%d GiB", d.StorageGiB)
		}
		table.Row(d.Name, d.Engine, version, term.StatusBadge(w, status), d.ZoneSlug, storage)
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(databases), "database", "databases"))
	return nil
}

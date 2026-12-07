package db

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.Streams.ErrOut, "Loading databases in "+workspace)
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
		fmt.Fprintf(w, "No databases in %s.\n", workspace)
		return nil
	}

	table := term.NewTable(w, "NAME", "STATUS", "ENGINE", "VERSION", "PUBLIC")
	for i := range databases {
		table.Row(
			term.Bold(w, databases[i].Slug),
			term.StatusBadge(w, (databases[i].Status)),
			databases[i].Engine,
			orDash(databases[i].Version),
			strconv.FormatBool(databases[i].PublicAccess),
		)
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(databases), "database", "databases"))
	return nil
}

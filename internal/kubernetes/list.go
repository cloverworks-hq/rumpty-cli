package kubernetes

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

// List prints the workspace's clusters.
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Loading clusters")
	clusters, err := rt.API().ListClusters(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	// A kubeconfig holds cluster credentials, so never print it here.
	for i := range clusters {
		clusters[i].Kubeconfig = ""
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, clusters)
	}
	if len(clusters) == 0 {
		fmt.Fprintln(w, "No clusters.")
		return nil
	}

	table := term.NewTable(w, "NAME", "SLUG", "STATUS", "VERSION", "ZONE")
	for i := range clusters {
		c := &clusters[i]
		status := c.DisplayStatus
		if status == "" {
			status = c.Status
		}
		table.Row(c.Name, c.Slug, term.StatusBadge(w, status), c.Version, vm.ZoneLabel(c.ZoneSlug))
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(clusters), "cluster", "clusters"))
	return nil
}

package kubernetes

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

// Get prints one cluster's details.
func Get(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Loading clusters")
	clusters, err := rt.API().ListClusters(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	target, err := findCluster(clusters, ref, workspace)
	if err != nil {
		return err
	}

	spin = term.StartLoading(rt.ErrOut(), "Loading "+target.Name)
	cluster, err := rt.API().GetCluster(ctx, workspace, target.UID)
	spin.Stop()
	if err != nil {
		return err
	}

	// A kubeconfig holds cluster credentials, so never print it here.
	cluster.Kubeconfig = ""

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, cluster)
	}

	field := func(label, value string) {
		if value == "" {
			value = "-"
		}
		fmt.Fprintf(w, "%-10s%s\n", label+":", value)
	}

	status := cluster.DisplayStatus
	if status == "" {
		status = cluster.Status
	}
	field("Name", cluster.Name)
	field("Slug", cluster.Slug)
	field("UID", cluster.UID)
	field("Status", status)
	field("Version", cluster.Version)
	field("Zone", vm.ZoneLabel(cluster.ZoneSlug))
	field("Endpoint", cluster.Endpoint)

	return nil
}

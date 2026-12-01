package vm

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// ListSnapshots shows a VM's snapshots, newest first, found by VM name, slug or uid.
func ListSnapshots(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(out(rt), "Loading snapshots for "+ref)
	defer spin.Stop()
	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	snapshots, err := rt.API().ListVMSnapshots(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("list snapshots for %s: %w", target.Slug, err)
	}
	spin.Stop()
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, snapshots)
	}
	if len(snapshots) == 0 {
		fmt.Fprintf(w, "No snapshots for %s.\n", target.Slug)
		return nil
	}

	table := term.NewTable(w, "NAME", "STATUS", "SIZE", "CREATED", "UID")
	for i := range snapshots {
		s := &snapshots[i]
		table.Row(
			term.Bold(w, snapshotName(s)),
			term.StatusBadge(w, orDash(s.Status)),
			snapshotSize(s),
			orDash(s.CreatedAt),
			s.UID,
		)
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, plural(len(snapshots), "snapshot", "snapshots"))
	return nil
}

func snapshotName(s *api.VMSnapshot) string {
	if name := strings.TrimSpace(s.Name); name != "" {
		return name
	}
	return orDash(s.Slug)
}

// snapshotSize is "—" until the snapshot has a size: the API reports 0 bytes
// while it is still being created.
func snapshotSize(s *api.VMSnapshot) string {
	if s.ConsumedBytes == 0 {
		return "—"
	}
	return formatBytes(s.ConsumedBytes)
}

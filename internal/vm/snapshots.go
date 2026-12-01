package vm

import (
	"context"
	"fmt"
	"strings"
	"time"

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

// DeleteSnapshot deletes one snapshot of a VM, found by the snapshot's name,
// slug or uid, after confirming unless yes is set. Without a terminal it
// refuses unless yes is set. Deletion is asynchronous, so it waits for the
// operation to finish.
func DeleteSnapshot(ctx context.Context, rt *app.Runtime, vmRef, snapshotRef string, yes bool) error {
	w := out(rt)
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+vmRef)
	defer func() { spin.Stop() }()

	target, err := Find(ctx, rt, vmRef)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	snapshots, err := rt.API().ListVMSnapshots(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("list snapshots for %s: %w", target.Slug, err)
	}
	snapshot, err := findSnapshot(snapshots, snapshotRef, target.Slug)
	if err != nil {
		return err
	}
	label := snapshotName(snapshot)

	if !yes {
		spin.Stop()
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to delete snapshot %s of %s without confirmation; pass --yes to skip the prompt", label, target.Slug)
		}
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Delete snapshot %s of %s? It can't be restored afterwards", label, target.Slug))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Deleting snapshot "+label)
	} else {
		spin.Update("Deleting snapshot " + label)
	}

	result, err := rt.API().DeleteVMSnapshot(ctx, workspace, target.UID, snapshot.UID, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("delete snapshot %s of %s: %w", label, target.Slug, err)
	}
	if !result.IsCompleted && strings.TrimSpace(result.OperationID) != "" {
		spin.Update("Waiting for snapshot " + label + " to be deleted")
		wait := operationWait{
			timeout: fmt.Errorf("timed out waiting for snapshot %s of %s to be deleted", label, target.Slug),
			failed:  fmt.Errorf("failed to delete snapshot %s of %s", label, target.Slug),
		}
		if err := waitForOperation(ctx, rt, result.OperationID, wait); err != nil {
			return err
		}
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Deleted snapshot %s of %s", label, target.Slug)+
		term.Muted(w, " ("+formatElapsed(time.Since(started))+")")))
	return nil
}

// findSnapshot picks the snapshot whose uid, slug or name is ref. A name that
// several snapshots share is ambiguous, so the uid is asked for instead.
func findSnapshot(snapshots []api.VMSnapshot, ref, vmSlug string) (*api.VMSnapshot, error) {
	ref = strings.TrimSpace(ref)
	for i := range snapshots {
		if snapshots[i].UID == ref {
			return &snapshots[i], nil
		}
	}
	var matches []*api.VMSnapshot
	for i := range snapshots {
		if snapshots[i].Slug == ref || snapshots[i].Name == ref {
			matches = append(matches, &snapshots[i])
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no snapshot %q on %s; list them with: rumpty vm snapshot ls %s", ref, vmSlug, vmSlug)
	default:
		uids := make([]string, 0, len(matches))
		for _, s := range matches {
			uids = append(uids, s.UID)
		}
		return nil, fmt.Errorf("%d snapshots of %s are named %q; give the uid instead: %s", len(matches), vmSlug, ref, strings.Join(uids, ", "))
	}
}

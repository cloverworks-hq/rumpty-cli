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
	spin := term.StartLoading(rt.ErrOut(), "Loading snapshots for "+ref)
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
	term.Summary(w, term.Plural(len(snapshots), "snapshot", "snapshots"))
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
	return term.Bytes(byteCount(s.ConsumedBytes))
}

func CreateSnapshot(ctx context.Context, rt *app.Runtime, vmRef, name string) error {
	started := time.Now()
	if name == "" {
		name = started.UTC().Format("snapshot-20060102-150405")
	}
	spin := term.StartSpinner(rt.ErrOut(), "Finding "+vmRef)
	defer spin.Stop()
	target, err := Find(ctx, rt, vmRef)
	if err != nil {
		return err
	}

	spin.Update("Creating snapshot " + name)
	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().CreateVMSnapshot(ctx, workspace, target.UID, name, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("create snapshot %q of %s: %w", name, target.Slug, err)
	}
	opID := strings.TrimSpace(result.OperationID)
	if opID == "" {
		return fmt.Errorf("create snapshot %q of %s: response did not include an operation ID", name, target.Slug)
	}
	wait := operationWait{
		timeout: fmt.Errorf("timed out waiting for snapshot %q of %s (operation %s)", name, target.Slug, opID),
		failed:  fmt.Errorf("failed to create snapshot %q of %s (operation %s)", name, target.Slug, opID),
		maxWait: lifecyclePollTimeout,
		still: app.StillRunning{
			What:  fmt.Sprintf("Snapshot %s is still being created", name),
			Check: "rumpty vm snapshot ls " + target.Slug,
		},
	}
	if result.Status.Failed() {
		return wait.failed
	}
	if !result.Status.Succeeded() {
		spin.Update("Waiting for snapshot " + name)
		if err := waitForOperation(ctx, rt, opID, wait, spin); err != nil {
			return err
		}
	}

	spin.Stop()
	w := rt.Streams.Out
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Created snapshot %q of %s", name, target.Slug)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

// DeleteSnapshot deletes one snapshot of a VM, found by the snapshot's name,
// slug or uid, after confirming unless yes is set. Without a terminal it
// refuses unless yes is set. Deletion is asynchronous, so it waits for the
// operation to finish.
func DeleteSnapshot(ctx context.Context, rt *app.Runtime, vmRef, snapshotRef string, yes bool) error {
	w := rt.ErrOut()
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
			still: app.StillRunning{
				What:  fmt.Sprintf("Snapshot %s is still being deleted", label),
				Check: "rumpty vm snapshot ls " + target.Slug,
			},
		}
		if err := waitForOperation(ctx, rt, result.OperationID, wait, spin); err != nil {
			return err
		}
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Deleted snapshot %s of %s", label, target.Slug)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

func RestoreSnapshot(ctx context.Context, rt *app.Runtime, vmRef, snapshotRef string, yes bool) error {
	if !yes && !rt.Streams.InputIsTerminal() {
		return fmt.Errorf("refusing to restore a VM without confirmation; pass --yes to skip the prompt")
	}

	finding := term.StartLoading(rt.ErrOut(), "Finding "+vmRef)
	target, err := Find(ctx, rt, vmRef)
	if err != nil {
		finding.Stop()
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	snapshots, err := rt.API().ListVMSnapshots(ctx, workspace, target.UID)
	finding.Stop()
	if err != nil {
		return fmt.Errorf("list snapshots for %s: %w", target.Slug, err)
	}
	snapshot, err := findSnapshot(snapshots, snapshotRef, target.Slug)
	if err != nil {
		return err
	}
	label := snapshotName(snapshot)
	if snapshot.Status != api.SnapshotAvailable {
		return fmt.Errorf("snapshot %q of %s must be available to restore (status: %s)", label, target.Slug, orDash(snapshot.Status))
	}

	progress := rt.ErrOut()
	if !yes {
		confirmed, err := term.Confirm(rt.Streams.In, progress,
			fmt.Sprintf("Restore %s from snapshot %q? Changes made to its disk after the snapshot will be lost", target.Slug, label))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(progress, term.Muted(progress, "Cancelled"))
			return nil
		}
	}

	started := time.Now()
	spin := term.StartSpinner(progress, "Restoring "+target.Slug)
	defer spin.Stop()
	result, err := rt.API().RestoreVMSnapshot(ctx, workspace, target.UID, snapshot.UID, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("restore %s from snapshot %q: %w", target.Slug, label, err)
	}
	opID := strings.TrimSpace(result.OperationID)
	if opID == "" {
		return fmt.Errorf("restore %s from snapshot %q: response did not include an operation ID", target.Slug, label)
	}
	wait := operationWait{
		timeout: fmt.Errorf("timed out waiting for restore of %s (operation %s)", target.Slug, opID),
		failed:  fmt.Errorf("failed to restore %s from snapshot %q (operation %s)", target.Slug, label, opID),
		maxWait: lifecyclePollTimeout,
		still: app.StillRunning{
			What:  fmt.Sprintf("%s is still being restored from snapshot %s", target.Slug, label),
			Check: "rumpty vm get " + target.Slug,
		},
	}
	if result.Status.Failed() {
		return wait.failed
	}
	if !result.Status.Succeeded() {
		spin.Update("Waiting for restore of " + target.Slug)
		if err := waitForOperation(ctx, rt, opID, wait, spin); err != nil {
			return err
		}
	}

	spin.Stop()
	out := rt.Streams.Out
	_, err = fmt.Fprintln(out, term.Success(out, fmt.Sprintf("Restored %s from snapshot %q", target.Slug, label)+
		term.Muted(out, " ("+term.Elapsed(time.Since(started))+")")))
	return err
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

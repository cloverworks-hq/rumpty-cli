package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	snapshotPollInterval = 3 * time.Second
	snapshotPollTimeout  = 15 * time.Minute
)

// ListSnapshots prints a database's snapshots, newest first.
func ListSnapshots(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading snapshots of "+ref)
	target, err := Find(ctx, rt, ref)
	if err != nil {
		spin.Stop()
		return err
	}
	snapshots, err := rt.API().ListDatabaseSnapshots(ctx, strings.TrimSpace(rt.Config.Workspace), target.UID)
	spin.Stop()
	if err != nil {
		return fmt.Errorf("list snapshots of %s: %w", target.Slug, err)
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, snapshots)
	}
	if len(snapshots) == 0 {
		fmt.Fprintf(w, "No snapshots of %s. Take one with: rumpty db snapshot create %s\n", target.Slug, target.Slug)
		return nil
	}
	table := term.NewTable(w, "NAME", "STATUS", "SIZE", "TYPE", "CREATED")
	for i := range snapshots {
		s := &snapshots[i]
		table.Row(s.Name, term.StatusBadge(w, s.Status), term.Bytes(s.ConsumedBytes), snapshotType(s), s.CreatedAt.Local().Format("Jan 2 15:04"))
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(snapshots), "snapshot", "snapshots"))
	return nil
}

func snapshotType(s *api.DatabaseSnapshot) string {
	if !s.Automatic {
		return "manual"
	}
	if s.ExpiresAt != nil {
		return "daily, expires " + s.ExpiresAt.Local().Format("Jan 2")
	}
	return "daily"
}

// CreateSnapshot takes a snapshot of a database and waits until it is
// available. name defaults to <db>-YYYYMMDD-HHMM.
func CreateSnapshot(ctx context.Context, rt *app.Runtime, ref, name string) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer func() { spin.Stop() }()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = target.Slug + "-" + started.UTC().Format("20060102-1504")
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin.Update("Taking snapshot " + name)
	if _, err := rt.API().CreateDatabaseSnapshot(ctx, workspace, target.UID, name, api.NewIdempotencyKey()); err != nil {
		return fmt.Errorf("snapshot %s: %w", target.Slug, err)
	}

	// Wait on the snapshot itself rather than the operation: its status is
	// what users see.
	spin.Update("Waiting for snapshot " + name)
	still := app.StillRunning{What: "Snapshot " + name + " is still being taken", Check: "rumpty db snapshot ls " + target.Slug}
	err = rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		return waitForSnapshot(ctx, rt, workspace, &target, name)
	})
	if err != nil {
		return err
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Took snapshot %s of %s", name, target.Slug)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

func waitForSnapshot(ctx context.Context, rt *app.Runtime, workspace string, target *api.Database, name string) error {
	deadline := time.Now().Add(snapshotPollTimeout)
	ticker := time.NewTicker(snapshotPollInterval)
	defer ticker.Stop()
	for {
		snapshots, err := rt.API().ListDatabaseSnapshots(ctx, workspace, target.UID)
		if err != nil {
			return fmt.Errorf("check snapshots of %s: %w", target.Slug, err)
		}
		for i := range snapshots {
			if snapshots[i].Name != name {
				continue
			}
			switch strings.ToLower(snapshots[i].Status) {
			case "available":
				return nil
			case "failed":
				return fmt.Errorf("snapshot %s of %s failed", name, target.Slug)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for snapshot %s of %s; check it with: rumpty db snapshot ls %s", name, target.Slug, target.Slug)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

const restorePollTimeout = 30 * time.Minute

// RestoreSnapshot restores a database in place from one of its snapshots,
// found by name, slug or uid, after confirming unless yes is set. Without a
// terminal it refuses unless yes is set. It waits until the database is ready.
func RestoreSnapshot(ctx context.Context, rt *app.Runtime, dbRef, snapshotRef string, yes bool) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+dbRef)
	defer func() { spin.Stop() }()

	target, err := Find(ctx, rt, dbRef)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	snapshots, err := rt.API().ListDatabaseSnapshots(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("list snapshots of %s: %w", target.Slug, err)
	}
	snapshot, err := findSnapshot(snapshots, snapshotRef, target.Slug)
	if err != nil {
		return err
	}

	if !yes {
		spin.Stop()
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to restore %s without confirmation; pass --yes to skip the prompt", target.Slug)
		}
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Restore %s from snapshot %s? Its current data is replaced, and anything written since the snapshot is lost", target.Slug, snapshot.Name))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Restoring "+target.Slug)
	} else {
		spin.Update("Restoring " + target.Slug)
	}

	if _, err := rt.API().RestoreDatabaseSnapshot(ctx, workspace, target.UID, snapshot.UID, api.NewIdempotencyKey()); err != nil {
		return fmt.Errorf("restore %s from %s: %w", target.Slug, snapshot.Name, err)
	}

	// The database goes to provisioning while it restores, then back to ready.
	spin.Update("Waiting for " + target.Slug + " to be ready")
	still := app.StillRunning{What: target.Slug + " is still being restored from " + snapshot.Name, Check: "rumpty db info " + target.Slug}
	err = rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		return waitForRestore(ctx, rt, workspace, &target, started)
	})
	if err != nil {
		return err
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Restored %s from %s", target.Slug, snapshot.Name)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

func waitForRestore(ctx context.Context, rt *app.Runtime, workspace string, target *api.Database, started time.Time) error {
	deadline := time.Now().Add(restorePollTimeout)
	ticker := time.NewTicker(snapshotPollInterval)
	defer ticker.Stop()
	seenBusy := false
	for {
		database, err := rt.API().GetDatabase(ctx, workspace, target.UID)
		if err != nil {
			return fmt.Errorf("check %s: %w", target.Slug, err)
		}
		switch status := strings.ToLower(database.Status); {
		case status == "failed" || status == "error":
			return fmt.Errorf("restore of %s failed; check it with: rumpty db info %s", target.Slug, target.Slug)
		case status == "ready" && (seenBusy || time.Since(started) > 30*time.Second):
			return nil
		case status != "ready":
			seenBusy = true
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s to be ready; check it with: rumpty db info %s", target.Slug, target.Slug)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// findSnapshot picks the snapshot whose uid, slug or name is ref. A name
// several snapshots share is ambiguous, so the uid is asked for instead.
func findSnapshot(snapshots []api.DatabaseSnapshot, ref, dbSlug string) (*api.DatabaseSnapshot, error) {
	ref = strings.TrimSpace(ref)
	for i := range snapshots {
		if snapshots[i].UID == ref {
			return &snapshots[i], nil
		}
	}
	var matches []*api.DatabaseSnapshot
	for i := range snapshots {
		if snapshots[i].Slug == ref || snapshots[i].Name == ref {
			matches = append(matches, &snapshots[i])
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no snapshot %q of %s; list them with: rumpty db snapshot ls %s", ref, dbSlug, dbSlug)
	default:
		return nil, fmt.Errorf("%d snapshots of %s are named %q; use the uid from: rumpty db snapshot ls %s -o json", len(matches), dbSlug, ref, dbSlug)
	}
}

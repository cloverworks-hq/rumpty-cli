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
				spin.Stop()
				fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Took snapshot %s of %s", name, target.Slug)+
					term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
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

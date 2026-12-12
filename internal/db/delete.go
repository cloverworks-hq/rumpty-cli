package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	deletePollInterval = 2 * time.Second
	deletePollTimeout  = 10 * time.Minute
)

// Delete queues deletion of a database, confirming with the user first unless
// yes is set. The database's snapshots are kept.
func Delete(ctx context.Context, rt *app.Runtime, ref string, yes bool) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer spin.Stop()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}

	if !yes {
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to delete database %s without confirmation; pass --yes to skip the prompt", target.Slug)
		}
		spin.Stop()
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Delete database %s? All data is destroyed and snapshots are detached", target.Slug))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Deleting "+target.Slug)
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().DeleteDatabase(ctx, workspace, target.UID, api.NewIdempotencyKey())
	if err != nil {
		return err
	}

	if err := waitForDelete(ctx, rt, workspace, result.OperationID, target.Slug, spin); err != nil {
		return err
	}
	spin.Stop()

	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Deleted %s", target.Slug)+term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

func waitForDelete(ctx context.Context, rt *app.Runtime, workspace, operationID, slug string, spin *term.Spinner) error {
	spin.Update("Waiting for " + slug + " to be deleted")
	still := app.StillRunning{What: "Database " + slug + " is still being deleted", Check: "rumpty db ls"}
	err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		_, err := api.WaitOperation(ctx, rt.API(), workspace, operationID, api.WaitOptions{Interval: deletePollInterval, Timeout: deletePollTimeout})
		return err
	})
	switch {
	case errors.Is(err, api.ErrOperationTimeout):
		return fmt.Errorf("timed out waiting for %s to be deleted", slug)
	case errors.Is(err, api.ErrOperationFailed):
		return fmt.Errorf("delete failed for %s", slug)
	}
	return err
}

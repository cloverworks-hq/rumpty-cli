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
	rotatePollInterval = 2 * time.Second
	rotatePollTimeout  = 15 * time.Minute
)

// RotatePassword rotates a database's password, confirming with the user
// first unless yes is set. It waits for the rotation to finish, then prints
// the new password once.
func RotatePassword(ctx context.Context, rt *app.Runtime, ref string, yes bool) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer spin.Stop()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	if engine := strings.ToLower(strings.TrimSpace(target.Engine)); engine != "postgres" {
		return fmt.Errorf("password rotation is only supported on PostgreSQL; %s runs %s", target.Slug, target.Engine)
	}
	if status := strings.ToLower(strings.TrimSpace(target.Status)); status != "ready" {
		return fmt.Errorf("password rotation needs the database ready; %s is %s", target.Slug, target.Status)
	}

	if !yes {
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to rotate the password for %s without confirmation; pass --yes to skip the prompt", target.Slug)
		}
		spin.Stop()
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Rotate the password for %s? Clients using the old password fail when they next reconnect", target.Slug))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Rotating password for "+target.Slug)
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().RotateDatabasePassword(ctx, workspace, target.UID, api.NewIdempotencyKey())
	if err != nil {
		return err
	}

	if err := waitForRotation(ctx, rt, workspace, result.OperationID, target.Slug, spin); err != nil {
		return err
	}
	spin.Stop()

	creds, err := rt.API().GetDatabaseCredentials(ctx, workspace, target.UID)
	if err != nil {
		fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Rotated password for %s", target.Slug)))
		return fmt.Errorf("the rotation succeeded, but reading the new password failed: %w", err)
	}

	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Rotated password for %s", target.Slug)+term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	fmt.Fprintf(w, "New password: %s\n", creds.Password)
	fmt.Fprintln(w, term.Muted(w, "The new password prints here once. Get it again with: rumpty db info "+target.Slug+" --show-password"))
	return nil
}

func waitForRotation(ctx context.Context, rt *app.Runtime, workspace, operationID, slug string, spin *term.Spinner) error {
	spin.Update("Waiting for " + slug + "'s password rotation to finish")

	deadline := time.Now().Add(rotatePollTimeout)
	ticker := time.NewTicker(rotatePollInterval)
	defer ticker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s's password rotation", slug)
		}

		op, err := rt.API().GetOperation(ctx, workspace, operationID)
		if err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(op.Status)) {
		case "failed":
			return fmt.Errorf("password rotation failed for %s; the old password still works", slug)
		case "succeeded":
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

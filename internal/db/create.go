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
	pollInterval = 2 * time.Second
	pollTimeout  = 10 * time.Minute
)

var (
	errOperationFailed  = errors.New("operation failed")
	errOperationTimeout = errors.New("timed out")
)

func Create(ctx context.Context, rt *app.Runtime, name, engine, version, plan, snapshotUID string, public bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("database name is required")
	}

	engine = strings.ToLower(strings.TrimSpace(engine))
	version = strings.TrimSpace(version)
	plan = strings.TrimSpace(plan)
	snapshotUID = strings.TrimSpace(snapshotUID)

	if snapshotUID == "" {
		if engine == "" || version == "" || plan == "" {
			return fmt.Errorf("engine, version, and plan are required unless creating from a snapshot")
		}
		switch engine {
		case "postgres", "postgresql", "mysql", "redis":
		default:
			return fmt.Errorf("invalid engine %q: must be one of postgres, postgresql, mysql, redis", engine)
		}
	}

	started := time.Now()
	spin := term.StartSpinner(rt.ErrOut(), "Creating database "+name)
	defer spin.Stop()

	workspace := strings.TrimSpace(rt.Config.Workspace)

	req := api.CreateDatabaseRequest{
		Name:         name,
		Engine:       engine,
		Version:      version,
		PlanSlug:     plan,
		PublicAccess: public,
	}
	if snapshotUID != "" {
		req.SnapshotUID = snapshotUID
	}

	result, err := rt.API().CreateDatabase(ctx, workspace, &req, api.NewIdempotencyKey())
	if err != nil {
		return err
	}
	if result.OperationID == "" || result.Database.UID == "" {
		return fmt.Errorf("create database %q: response did not include the database and operation IDs", name)
	}
	if result.Status == "failed" {
		return fmt.Errorf("create failed for %s (operation %s)", name, result.OperationID)
	}

	if err := waitForDatabase(ctx, rt, result.OperationID, result.Database.Name, spin); err != nil {
		return fmt.Errorf("waiting for database %q: %w", name, err)
	}

	spin.Stop()

	w := rt.Streams.Out
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Created database %s %s",
		result.Database.Name,
		term.Muted(w, "("+term.Elapsed(time.Since(started))+")"))))
	fmt.Fprintln(w, term.Muted(w, fmt.Sprintf("Show connection details: rumpty db info %s", result.Database.Name)))
	return nil
}

func waitForDatabase(ctx context.Context, rt *app.Runtime, operationID, name string, spin *term.Spinner) error {
	spin.Update("Waiting for " + name + " to be ready")
	if strings.TrimSpace(operationID) == "" {
		return nil
	}
	deadline := time.Now().Add(pollTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	workspace := strings.TrimSpace(rt.Config.Workspace)
	opID := strings.TrimSpace(operationID)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return errOperationTimeout
		}

		op, err := rt.API().GetOperation(ctx, workspace, opID)
		if err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(op.Status)) {
		case "failed":
			return errOperationFailed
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

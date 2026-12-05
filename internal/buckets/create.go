package buckets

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
	pollTimeout  = 1 * time.Minute
)

var (
	errOperationFailed  = errors.New("operation failed")
	errOperationTimeout = errors.New("timed out")
)

func Create(ctx context.Context, rt *app.Runtime, name, visibility string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("bucket name is required")
	}

	spin := term.StartSpinner(rt.ErrOut(), "Creating bucket "+name)
	defer spin.Stop()

	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().CreateAssetBucket(ctx, workspace, api.CreateAssetBucketRequest{
		Name:       name,
		Visibility: strings.TrimSpace(visibility),
	}, api.NewIdempotencyKey())

	if err != nil {
		return err
	}
	if result.OperationID == "" || result.Bucket.UID == "" {
		return fmt.Errorf("create bucket %q: response did not include the bucket and operation IDs", name)
	}
	if result.Status == "failed" {
		return fmt.Errorf("create failed for %s (operation %s)", name, result.OperationID)
	}

	if err := waitForBucket(ctx, rt, result.OperationID, result.Bucket.Name, spin); err != nil {
		return fmt.Errorf("waiting for bucket %q: %w", name, err)
	}
	spin.Stop()
	w := rt.Streams.Out
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Created bucket %s", name)))
	return nil
}

func waitForBucket(ctx context.Context, rt *app.Runtime, operationID, name string, spin *term.Spinner) error {
	if strings.TrimSpace(operationID) == "" {
		return nil
	}
	spin.Update("Waiting for " + name + " to be ready")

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

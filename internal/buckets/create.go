package buckets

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
	pollInterval = 2 * time.Second
	pollTimeout  = 1 * time.Minute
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
	if result.Status.Failed() {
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

	workspace := strings.TrimSpace(rt.Config.Workspace)
	still := app.StillRunning{What: "Bucket " + name + " is still being created", Check: "rumpty bucket ls"}
	return rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		_, err := api.WaitOperation(ctx, rt.API(), workspace, strings.TrimSpace(operationID), api.WaitOptions{Interval: pollInterval, Timeout: pollTimeout})
		return err
	})
}

package api

import (
	"context"
	"errors"
	"net/url"
	"time"
)

var (
	ErrOperationFailed  = errors.New("operation failed")
	ErrOperationTimeout = errors.New("timed out")
)

type OperationGetter interface {
	GetOperation(ctx context.Context, workspace, operationID string) (Operation, error)
}

type WaitOptions struct {
	Interval time.Duration
	Timeout  time.Duration
}

func (c *Client) GetOperation(ctx context.Context, workspace, operationID string) (Operation, error) {
	var data Operation
	opts := requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
		},
	}
	path := "/v1/operations/" + url.PathEscape(operationID)
	if err := c.getWithOptions(ctx, path, &data, opts); err != nil {
		return Operation{}, err
	}
	return data, nil
}

// ListOperations returns the workspace's operations, newest first.
func (c *Client) ListOperations(ctx context.Context, workspace string) ([]Operation, error) {
	data := []Operation{}
	opts := requestOptions{headers: map[string]string{headerWorkspaceSlug: workspace}}
	if err := c.getWithOptions(ctx, "/v1/operations", &data, opts); err != nil {
		return nil, err
	}
	return data, nil
}

func WaitOperation(ctx context.Context, client OperationGetter, workspace, operationID string, opts WaitOptions) (Operation, error) {
	deadline := time.Now().Add(opts.Timeout)
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()

	var last Operation
	for {
		if err := ctx.Err(); err != nil {
			return last, err
		}
		if time.Now().After(deadline) {
			return last, ErrOperationTimeout
		}
		op, err := client.GetOperation(ctx, workspace, operationID)
		if err != nil {
			return last, err
		}
		last = op
		if op.Status.Failed() {
			return op, ErrOperationFailed
		}
		if op.Status.Done() {
			return op, nil
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-ticker.C:
		}
	}
}

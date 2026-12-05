package api

import (
	"context"
	"net/url"
)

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

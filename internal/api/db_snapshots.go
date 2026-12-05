package api

import (
	"context"
	"net/url"
	"time"
)

// DatabaseSnapshot is a point-in-time copy of a database.
type DatabaseSnapshot struct {
	UID                string     `json:"uid"`
	DatabaseUID        string     `json:"database_uid"`
	SourceDatabaseName string     `json:"source_database_name"`
	SourceEngine       string     `json:"source_engine,omitempty"`
	SourceVersion      string     `json:"source_version,omitempty"`
	Detached           bool       `json:"detached"`
	Name               string     `json:"name"`
	Slug               string     `json:"slug"`
	Status             string     `json:"status"`
	ConsumedBytes      int64      `json:"consumed_bytes"`
	Automatic          bool       `json:"automatic"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// DatabaseSnapshotOperation is the queued result of taking a snapshot.
type DatabaseSnapshotOperation struct {
	OperationID string `json:"operation_id"`
	DatabaseUID string `json:"database_uid"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	IsCompleted bool   `json:"is_completed,omitempty"`
}

// ListDatabaseSnapshots returns a database's snapshots.
func (c *Client) ListDatabaseSnapshots(ctx context.Context, workspace, dbUID string) ([]DatabaseSnapshot, error) {
	data := []DatabaseSnapshot{}
	if err := c.getWithOptions(ctx, dbPath(dbUID)+"/snapshots", &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	return data, nil
}

// CreateDatabaseSnapshot queues a snapshot of a database.
func (c *Client) CreateDatabaseSnapshot(ctx context.Context, workspace, dbUID, name, idempotency string) (DatabaseSnapshotOperation, error) {
	req := struct {
		Name string `json:"name"`
	}{Name: name}
	var data DatabaseSnapshotOperation
	err := c.post(ctx, dbPath(dbUID)+"/snapshots", req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// RestoreDatabaseSnapshot queues restoring a database, in place, from one of
// its snapshots.
func (c *Client) RestoreDatabaseSnapshot(ctx context.Context, workspace, dbUID, snapshotUID, idempotency string) (DatabaseSnapshotOperation, error) {
	var data DatabaseSnapshotOperation
	path := dbPath(dbUID) + "/snapshots/" + url.PathEscape(snapshotUID) + "/restore"
	err := c.post(ctx, path, struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

package api

import (
	"context"
	"net/url"
)

// Database is a managed database in a workspace.
type Database struct {
	UID           string `json:"uid"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Engine        string `json:"engine"`
	Version       string `json:"version,omitempty"`
	Status        string `json:"status"`
	DisplayStatus string `json:"display_status"`
	PlanSlug      string `json:"plan_slug,omitempty"`
	ZoneSlug      string `json:"zone_slug"`
	StorageGiB    int    `json:"storage_gib"`
	VCPU          int    `json:"vcpu"`
	MemoryMiB     int    `json:"memory_mib"`
	Host          string `json:"host,omitempty"`
	Port          int    `json:"port,omitempty"`
	PublicAccess  bool   `json:"public_access"`
}

// DatabaseOperationResult is returned when a database operation is queued.
type DatabaseOperationResult struct {
	OperationID string          `json:"operation_id"`
	Database    Database        `json:"database"`
	Status      OperationStatus `json:"status"`
}

type CreateDatabaseRequest struct {
	Name         string `json:"name"`
	Engine       string `json:"engine,omitempty"`
	Version      string `json:"version,omitempty"`
	PlanSlug     string `json:"plan_slug,omitempty"`
	PublicAccess bool   `json:"public_access,omitempty"`
	SnapshotUID  string `json:"snapshot_uid,omitempty"`
}

func dbPath(uid string) string {
	return "/v1/databases/" + url.PathEscape(uid)
}

// ListDatabases returns the databases in a workspace.
func (c *Client) ListDatabases(ctx context.Context, workspace string) ([]Database, error) {
	var data []Database
	if err := c.getWithOptions(ctx, "/v1/databases", &data, requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
		},
	}); err != nil {
		return nil, err
	}
	if data == nil {
		return []Database{}, nil
	}
	return data, nil
}

func (c *Client) CreateDatabase(ctx context.Context, workspace string, req *CreateDatabaseRequest, idempotency string) (DatabaseOperationResult, error) {
	var data DatabaseOperationResult
	err := c.post(ctx, "/v1/databases", req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// DeleteDatabase queues deletion of a database. The database's snapshots are
// kept, detached from the database.
func (c *Client) DeleteDatabase(ctx context.Context, workspace, uid, idempotency string) (DatabaseOperationResult, error) {
	var data DatabaseOperationResult
	err := c.deleteWithOptions(ctx, dbPath(uid), &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// GetDatabase returns one database.
func (c *Client) GetDatabase(ctx context.Context, workspace, uid string) (Database, error) {
	var data Database
	err := c.getWithOptions(ctx, dbPath(uid), &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

// DatabaseCredentials are a database's secrets. Treat the connection strings
// like the password itself: they embed it in plain text.
type DatabaseCredentials struct {
	Username                 string `json:"username"`
	Password                 string `json:"password"` //nolint:gosec // mirrors the API credentials response; carrying the password is the point of this endpoint
	ConnectionString         string `json:"connection_string"`
	InternalConnectionString string `json:"internal_connection_string,omitempty"`
	CACertificate            string `json:"ca_certificate,omitempty"`
}

// GetDatabaseCredentials returns the database's secrets. Requires the secrets
// read permission (owner, admin or developer); viewers get 403.
func (c *Client) GetDatabaseCredentials(ctx context.Context, workspace, uid string) (DatabaseCredentials, error) {
	var data DatabaseCredentials
	err := c.getWithOptions(ctx, dbPath(uid)+"/credentials", &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

// RotateDatabasePassword queues password rotation. The response carries the
// queued operation only; the new password is readable through
// GetDatabaseCredentials once the operation succeeds.
func (c *Client) RotateDatabasePassword(ctx context.Context, workspace, uid, idempotency string) (DatabaseOperationResult, error) {
	var data DatabaseOperationResult
	err := c.post(ctx, dbPath(uid)+"/rotate-password", nil, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

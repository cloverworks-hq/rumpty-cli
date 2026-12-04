package api

import (
	"context"
	"net/url"
	"strconv"
)

// AuditLogEntry is one recorded action. The API names these fields in
// PascalCase, so the JSON tags keep that spelling.
type AuditLogEntry struct {
	UID          string         `json:"UID"`
	UserUID      string         `json:"UserUID"`
	WorkspaceUID string         `json:"WorkspaceUID,omitempty"`
	Description  string         `json:"Description"`
	Actor        string         `json:"Actor"`
	ActorType    string         `json:"ActorType"`
	Status       string         `json:"Status"`
	Action       string         `json:"Action"`
	Severity     string         `json:"Severity"`
	ResourceName string         `json:"ResourceName"`
	ResourceUID  string         `json:"ResourceUID"`
	Category     string         `json:"Category"`
	ResourceType string         `json:"ResourceType"`
	IPAddress    string         `json:"IPAddress"`
	UserAgent    string         `json:"UserAgent"`
	StatusCode   int            `json:"StatusCode"`
	Metadata     map[string]any `json:"Metadata"`
	CreatedAt    string         `json:"CreatedAt"`
}

// AuditLogQuery filters the audit log. Empty fields are not sent.
type AuditLogQuery struct {
	// WorkspaceSlug asks for every member's entries in that workspace, which
	// needs the owner or admin role. Empty means your own activity.
	WorkspaceSlug string
	Action        string
	ResourceType  string
	// From and To are RFC 3339 times.
	From     string
	To       string
	PageSize int
}

// ListAuditLogs returns audit log entries, newest first. Only actions that
// change something are recorded.
func (c *Client) ListAuditLogs(ctx context.Context, q *AuditLogQuery) ([]AuditLogEntry, error) {
	values := url.Values{}
	set := func(key, value string) {
		if value != "" {
			values.Set(key, value)
		}
	}
	set("workspace_slug", q.WorkspaceSlug)
	set("action", q.Action)
	set("resource_type", q.ResourceType)
	set("from", q.From)
	set("to", q.To)
	if q.PageSize > 0 {
		values.Set("page_size", strconv.Itoa(q.PageSize))
	}
	path := "/v1/audit-logs"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}

	var data []AuditLogEntry
	if err := c.get(ctx, path, &data); err != nil {
		return nil, err
	}
	if data == nil {
		return []AuditLogEntry{}, nil
	}
	return data, nil
}

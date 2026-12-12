package api

import (
	"context"
	"encoding/json"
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
	Page     int
	PageSize int
}

type AuditLogPage struct {
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// ListAuditLogs returns audit log entries, newest first. Only actions that
// change something are recorded.
func (c *Client) ListAuditLogs(ctx context.Context, q *AuditLogQuery) ([]AuditLogEntry, *AuditLogPage, error) {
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
	if q.Page > 0 {
		values.Set("page", strconv.Itoa(q.Page))
	}
	if q.PageSize > 0 {
		values.Set("page_size", strconv.Itoa(q.PageSize))
	}
	path := "/v1/audit-logs"
	if len(values) > 0 {
		path += "?" + values.Encode()
	}

	var data []AuditLogEntry
	var meta json.RawMessage
	if err := c.getPage(ctx, path, &data, &meta, requestOptions{}); err != nil {
		return nil, nil, err
	}
	if data == nil {
		data = []AuditLogEntry{}
	}
	return data, decodeAuditLogPage(meta), nil
}

func decodeAuditLogPage(raw json.RawMessage) *AuditLogPage {
	var page AuditLogPage
	if len(raw) == 0 || json.Unmarshal(raw, &page) != nil || page.Page < 1 || page.PageSize < 1 || page.Total < 0 {
		return nil
	}
	return &page
}

func (c *Client) GetAuditLog(ctx context.Context, workspaceSlug, uid string) (*AuditLogEntry, error) {
	path := "/v1/audit-logs/" + url.PathEscape(uid)
	if workspaceSlug != "" {
		path += "?" + url.Values{"workspace_slug": {workspaceSlug}}.Encode()
	}
	var entry AuditLogEntry
	if err := c.get(ctx, path, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestClient_ListAuditLogs(t *testing.T) {
	t.Parallel()

	payload := json.RawMessage(`[{
		"UID": "a-1", "UserUID": "u-1", "Description": "Created VM web-1", "Actor": "ada", "ActorType": "session",
		"Status": "successful", "Action": "vm.create.success", "Severity": "info", "ResourceName": "web-1",
		"ResourceUID": "vm-1", "Category": "compute", "ResourceType": "vm", "IPAddress": "203.0.113.7",
		"UserAgent": "rumpty", "StatusCode": 200, "Metadata": {"vm_uid": "vm-1"}, "CreatedAt": "2026-12-02T10:15:00Z"
	}]`)

	var path string
	var query url.Values
	var header string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		query = r.URL.Query()
		header = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", payload))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{
		WorkspaceSlug: "acme", Action: "vm.create", ResourceType: "vm",
		From: "2026-12-01T00:00:00Z", To: "2026-12-07T23:59:59Z", PageSize: 50,
	})
	require.NoError(t, err)
	assert.Equal(t, "/v1/audit-logs", path)
	assert.Empty(t, header, "the audit endpoint takes the workspace as a query parameter, not a header")
	assert.Equal(t, url.Values{
		"workspace_slug": {"acme"}, "action": {"vm.create"}, "resource_type": {"vm"},
		"from": {"2026-12-01T00:00:00Z"}, "to": {"2026-12-07T23:59:59Z"}, "page_size": {"50"},
	}, query)
	require.Len(t, got, 1)
	assert.Equal(t, "vm.create.success", got[0].Action)
	assert.Equal(t, "ada", got[0].Actor)
	assert.Equal(t, "203.0.113.7", got[0].IPAddress)
	assert.Equal(t, 200, got[0].StatusCode)
	assert.Equal(t, "vm-1", got[0].Metadata["vm_uid"])
}

func TestClient_ListAuditLogs_noFiltersSendsNoQuery(t *testing.T) {
	t.Parallel()

	var rawQuery string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{})
	require.NoError(t, err)
	assert.Empty(t, rawQuery)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestClient_ListAuditLogs_forbidden(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusForbidden, apiEnvelope(false, "you do not have permission to view this workspace's audit log", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{WorkspaceSlug: "acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission")
}

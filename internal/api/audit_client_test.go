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

	got, page, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{
		WorkspaceSlug: "acme", Action: "vm.create", ResourceType: "vm",
		From: "2026-12-01T00:00:00Z", To: "2026-12-07T23:59:59Z", Page: 3, PageSize: 50,
	})
	require.NoError(t, err)
	assert.Nil(t, page, "a server that sends no meta gives no page")
	assert.Equal(t, "/v1/audit-logs", path)
	assert.Empty(t, header, "the audit endpoint takes the workspace as a query parameter, not a header")
	assert.Equal(t, url.Values{
		"workspace_slug": {"acme"}, "action": {"vm.create"}, "resource_type": {"vm"},
		"from": {"2026-12-01T00:00:00Z"}, "to": {"2026-12-07T23:59:59Z"}, "page": {"3"}, "page_size": {"50"},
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

	got, page, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{})
	require.NoError(t, err)
	assert.Nil(t, page)
	assert.Empty(t, rawQuery)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestClient_ListAuditLogs_forbidden(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusForbidden, apiEnvelope(false, "you do not have permission to view this workspace's audit log", "", nil))
	}))

	_, _, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{WorkspaceSlug: "acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission")
}

func TestClient_ListAuditLogs_readsPageMeta(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		meta string
		want *api.AuditLogPage
	}{
		"meta":           {`{"total": 143, "page": 2, "page_size": 20}`, &api.AuditLogPage{Total: 143, Page: 2, PageSize: 20}},
		"null meta":      {`null`, nil},
		"malformed meta": {`"soon"`, nil},
		"zero page size": {`{"total": 5, "page": 1, "page_size": 0}`, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				env := apiEnvelope(true, "ok", "", json.RawMessage(`[]`))
				env["meta"] = json.RawMessage(tc.meta)
				writeJSON(t, w, http.StatusOK, env)
			}))

			_, page, err := api.NewClient(srv.URL, "tok").ListAuditLogs(context.Background(), &api.AuditLogQuery{})
			require.NoError(t, err)
			assert.Equal(t, tc.want, page)
		})
	}
}

func TestClient_GetAuditLog(t *testing.T) {
	t.Parallel()

	var path string
	var query url.Values
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		query = r.URL.Query()
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`{
			"UID": "a-1", "Action": "vm.create.requested", "Metadata": {"plan": "s-2vcpu-4gb"}}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetAuditLog(context.Background(), "acme", "a-1")
	require.NoError(t, err)
	assert.Equal(t, "/v1/audit-logs/a-1", path)
	assert.Equal(t, url.Values{"workspace_slug": {"acme"}}, query)
	assert.Equal(t, "vm.create.requested", got.Action)
	assert.Equal(t, "s-2vcpu-4gb", got.Metadata["plan"])
}

func TestClient_GetAuditLog_notFound(t *testing.T) {
	t.Parallel()

	var rawQuery, escapedPath string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		escapedPath = r.URL.EscapedPath()
		http.NotFound(w, r)
	}))

	_, err := api.NewClient(srv.URL, "tok").GetAuditLog(context.Background(), "", "a/1")
	require.Error(t, err)
	assert.Empty(t, rawQuery)
	assert.Equal(t, "/v1/audit-logs/a%2F1", escapedPath)
	var apiErr *api.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
}

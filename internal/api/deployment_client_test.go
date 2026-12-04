package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestClient_GetDeployment(t *testing.T) {
	t.Parallel()

	payload := json.RawMessage(`{
		"uid": "dep/1", "name": "My App", "slug": "my-app", "status": "active",
		"plan_slug": "launch", "vcpu": 1, "hourly_price_micros": 1250,
		"scale_to_zero_idle_minutes": 15,
		"previews": [{"uid": "pv-1", "pr_number": 42, "branch": "fix", "status": "ready", "public_url": "https://pr-42.example.app"}],
		"crashloop": {"state": "paused", "reason": "exit 1"},
		"running_replicas": 0
	}`)

	var workspace, path string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		path = r.URL.EscapedPath()
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", payload))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetDeployment(context.Background(), "acme", "dep/1")
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, "/v1/deployments/dep%2F1", path)
	assert.Equal(t, "my-app", got.Slug)
	assert.Equal(t, 1, got.VCPU)
	assert.Equal(t, int64(1250), got.HourlyPriceMicros)
	assert.Equal(t, 15, got.ScaleToZeroIdleMinutes)
	require.Len(t, got.Previews, 1)
	assert.Equal(t, 42, got.Previews[0].PRNumber)
	require.NotNil(t, got.Crashloop)
	assert.Equal(t, "paused", got.Crashloop.State)
	assert.Equal(t, "exit 1", got.Crashloop.Reason)
	require.NotNil(t, got.RunningReplicas)
	assert.Equal(t, 0, *got.RunningReplicas)
}

func TestClient_GetDeployment_notFound(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusNotFound, apiEnvelope(false, "deployment not found", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").GetDeployment(context.Background(), "acme", "nope")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "deployment not found")
}

func TestClient_ListRecentDeploymentRuns_sendsPageSize(t *testing.T) {
	t.Parallel()

	var query, path string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		path = r.URL.Path
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`[{"uid":"run-1","status":"ready"}]`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListRecentDeploymentRuns(context.Background(), "acme", "dep-1", 5)
	require.NoError(t, err)
	assert.Equal(t, "/v1/deployments/dep-1/runs", path)
	assert.Equal(t, "page_size=5", query)
	require.Len(t, got, 1)
	assert.Equal(t, "run-1", got[0].UID)
}

func TestClient_GetDeploymentActivity(t *testing.T) {
	t.Parallel()

	var query, path, workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		path = r.URL.Path
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`[{"date":"2026-11-18","count":2,"succeeded":1,"failed":1}]`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetDeploymentActivity(context.Background(), "acme", "dep-1", 7)
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, "/v1/deployments/dep-1/activity", path)
	assert.Equal(t, "days=7", query)
	assert.Equal(t, []api.DeploymentActivityDay{{Date: "2026-11-18", Count: 2, Succeeded: 1, Failed: 1}}, got)
}

func TestClient_GetDeploymentActivity_nullIsEmpty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetDeploymentActivity(context.Background(), "acme", "dep-1", 7)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

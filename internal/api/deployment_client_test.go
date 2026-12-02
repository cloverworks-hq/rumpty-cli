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
		"crashloop": {"state": "backoff", "reason": "exit 1"}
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
	assert.Equal(t, "exit 1", got.Crashloop.Reason)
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

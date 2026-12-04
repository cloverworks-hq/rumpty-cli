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

// attachedVolumeJSON is a volume as the API returns it while in use.
const attachedVolumeJSON = `{
	"uid": "019a9c40-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
	"name": "data-1",
	"slug": "data-1",
	"description": "Postgres data for web-1",
	"status": "in-use",
	"zone_slug": "olas-closet",
	"size_gib": 50,
	"filesystem": "ext4",
	"formatted": true,
	"vm_uid": "019a8f2c-7d41-7b3e-9c55-4e2f1a6b8d90",
	"vm_name": "web-1",
	"device_name": "/dev/vdb",
	"mount_path": "/mnt/rumpty/019a9c401a2b",
	"usage": {
		"total_bytes": 52710469632,
		"used_bytes": 5368709120,
		"available_bytes": 44655652864,
		"used_percent": 10.7,
		"sampled_at": "2026-11-18T11:29:30Z",
		"stale": false
	},
	"created_at": "2026-11-18T10:40:00Z",
	"attached_at": "2026-11-18T10:42:12Z"
}`

func TestClient_GetVolume(t *testing.T) {
	t.Parallel()

	var auth, workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/volumes/vol-1", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		auth = r.Header.Get("Authorization")
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(attachedVolumeJSON)))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.GetVolume(context.Background(), "production-team", "vol-1")

	require.NoError(t, err)
	assert.Equal(t, "Bearer tok", auth)
	assert.Equal(t, "production-team", workspace)
	assert.Equal(t, "data-1", got.Name)
	assert.Equal(t, "Postgres data for web-1", got.Description)
	assert.Equal(t, "web-1", got.VmName)
	assert.Equal(t, "/dev/vdb", got.DeviceName)
	assert.Equal(t, "/mnt/rumpty/019a9c401a2b", got.MountPath)
	assert.Equal(t, "2026-11-18T10:42:12Z", got.AttachedAt)
	assert.Empty(t, got.DetachedAt)
	require.NotNil(t, got.Usage)
	assert.Equal(t, int64(5368709120), got.Usage.UsedBytes)
	assert.InDelta(t, 10.7, got.Usage.UsedPercent, 0.001)
	assert.False(t, got.Usage.Stale)
}

func TestClient_GetVolume_notFound(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusNotFound, apiEnvelope(false, "volume not found", "", nil))
	}))

	client := api.NewClient(srv.URL, "tok")
	_, err := client.GetVolume(context.Background(), "production-team", "missing")

	var apiErr *api.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
}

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

func TestClient_ListBuckets(t *testing.T) {
	t.Parallel()

	payload, err := json.Marshal([]api.AssetBucket{
		{
			UID: "b-1", Name: "dev assets", Slug: "marketing-assets",
			Status: "ready", Visibility: "public",
			S3BucketName:     "assets-123",
			StorageUsedBytes: 52428800, FreeStorageBytes: 10737418240,
			CreatedAt:   "2026-11-18T10:24:00Z",
			CORSOrigins: []string{"https://www.acme.com"},
		},
		{
			UID: "b-2", Name: "Backups", Slug: "backups",
			Status: "provisioning", Visibility: "private",
			CreatedAt: "2026-11-19T09:00:00Z",
		},
	})
	require.NoError(t, err)

	var path, workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		path, workspace = r.URL.Path, r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(payload)))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListAssetBuckets(context.Background(), "ws-1")
	require.NoError(t, err)
	assert.Equal(t, "/v1/asset-buckets", path)
	assert.Equal(t, "ws-1", workspace)
	require.Len(t, got, 2)

	assert.Equal(t, "marketing-assets", got[0].Slug)
	assert.Equal(t, "ready", got[0].Status)
	assert.Equal(t, "public", got[0].Visibility)
	assert.Equal(t, int64(52428800), got[0].StorageUsedBytes)
	assert.Equal(t, []string{"https://www.acme.com"}, got[0].CORSOrigins)

	assert.Equal(t, "backups", got[1].Slug)
	assert.Equal(t, int64(0), got[1].StorageUsedBytes)
}

func TestClient_ListBuckets_nullIsEmpty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListAssetBuckets(context.Background(), "ws-1")
	require.NoError(t, err)
	assert.NotNil(t, got, "so -o json prints [] and not null")
	assert.Empty(t, got)
}

func TestClient_ListBuckets_forbidden(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusUnauthorized, apiEnvelope(false, "unathorized", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").ListAssetBuckets(context.Background(), "ws-1")
	require.ErrorContains(t, err, "unathorized")
}

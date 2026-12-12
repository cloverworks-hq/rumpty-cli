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

func TestClient_ListDatabasePlans(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/databases/plans", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", []map[string]any{{
			"name": "Seed", "slug": "database-seed-lag-1", "product": "database", "engine": "postgres", "zone_slug": "lag-1",
			"vcpu": 1, "memory_mib": 512, "included_disk_gib": 5, "monthly_price_cents": 200, "hourly_price_micros": 2739,
			"currency": "USD", "available": true,
		}}))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListDatabasePlans(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "database-seed-lag-1", got[0].Slug)
	assert.Equal(t, "postgres", got[0].Engine)
	assert.Equal(t, 5, got[0].IncludedDiskGiB)
	assert.EqualValues(t, 200, got[0].MonthlyPriceCents)
	assert.True(t, got[0].Available)
}

func TestClient_ListDatabasePlans_nullDataIsEmpty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListDatabasePlans(context.Background())
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestClient_ListDatabaseVersions(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/databases/versions", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", []map[string]any{
			{"uid": "v-1", "engine": "postgres", "version": "17", "architecture": "amd64", "available": true},
			{"engine": "redis", "version": "8.1", "available": true},
		}))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListDatabaseVersions(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, api.DatabaseVersion{UID: "v-1", Engine: "postgres", Version: "17", Architecture: "amd64", Available: true}, got[0])
	assert.Equal(t, "8.1", got[1].Version)
	assert.Empty(t, got[1].Architecture)
}

func TestClient_ListDatabaseVersions_nullDataIsEmpty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListDatabaseVersions(context.Background())
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestClient_ResizeDatabase(t *testing.T) {
	t.Parallel()

	var workspace, idempotency string
	var body map[string]any
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/databases/db-uid-1/resize", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		idempotency = r.Header.Get("X-Idempotency")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "database resize queued", "", map[string]any{
			"operation_id": "op-9",
			"database":     map[string]any{"uid": "db-uid-1", "name": "orders", "slug": "orders", "status": "provisioning", "plan_slug": "database-seed-lag-1"},
			"status":       "queued", "events_url": "/v1/operations/op-9/events", "is_replay": false,
		}))
	}))

	got, err := api.NewClient(srv.URL, "tok").ResizeDatabase(context.Background(), "production-team", "db-uid-1", "database-seed-lag-1", "key-1")
	require.NoError(t, err)
	assert.Equal(t, "production-team", workspace)
	assert.Equal(t, "key-1", idempotency)
	assert.Equal(t, "database-seed-lag-1", body["plan_slug"])
	assert.Equal(t, "op-9", got.OperationID)
	assert.Equal(t, "database-seed-lag-1", got.Database.PlanSlug)
}

func TestClient_ResizeDatabase_errorShowsServerMessage(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusBadRequest, apiEnvelope(false, "This database is already on the Seed plan.", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").ResizeDatabase(context.Background(), "production-team", "db-uid-1", "database-seed-lag-1", "key-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already on the Seed plan")
}

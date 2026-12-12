package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestClient_ListVMs(t *testing.T) {
	t.Parallel()

	payload, err := json.Marshal([]api.VM{
		{
			UID: "vm-1", Name: "Test VM 7", Slug: "test-vm7", Status: "running", DisplayStatus: "running",
			PlanSlug: "micro", VCPU: 1, MemoryMiB: 1024, DiskGiB: 20, ZoneSlug: "olas-closet",
			ImageSlug: "ubuntu-24-04", ImageName: "Ubuntu 24.04 LTS",
		},
		{UID: "vm-2", Name: "Dev box", Slug: "dev-box", Status: "stopped"},
	})
	require.NoError(t, err)

	var auth, workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		auth = r.Header.Get("Authorization")
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(payload)))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.ListVMs(context.Background(), "production-team")
	require.NoError(t, err)
	assert.Equal(t, "Bearer tok", auth)
	assert.Equal(t, "production-team", workspace)
	require.Len(t, got, 2)
	assert.Equal(t, "test-vm7", got[0].Slug)
	assert.Equal(t, "running", got[0].DisplayStatus)
	assert.Equal(t, "micro", got[0].PlanSlug)
	assert.Equal(t, 1, got[0].VCPU)
	assert.Equal(t, "Ubuntu 24.04 LTS", got[0].ImageName)
}

func TestClient_ListVMApps(t *testing.T) {
	t.Parallel()

	payload, err := json.Marshal([]api.VMApp{
		{
			UID: "app-1", Name: "OpenClaw", Slug: "openclaw", Status: "ready",
			Port: 18790, URL: "https://openclaw.app.stg.rumptycloud.com",
		},
	})
	require.NoError(t, err)

	var workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/apps", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(payload)))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.ListVMApps(context.Background(), "production-team", "vm-uid-7")
	require.NoError(t, err)
	assert.Equal(t, "production-team", workspace)
	require.Len(t, got, 1)
	assert.Equal(t, "openclaw", got[0].Slug)
	assert.Equal(t, 18790, got[0].Port)
}

func TestClient_ListVMSnapshots(t *testing.T) {
	t.Parallel()

	var workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/snapshots", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", []map[string]any{{
			"uid": "snap-1", "vm_uid": "vm-uid-7", "source_vm_name": "web-1", "detached": false,
			"name": "before-upgrade", "slug": "before-upgrade", "status": "available",
			"consumed_bytes": 1073741824, "created_at": "2026-11-18T12:00:00Z", "updated_at": "2026-11-18T12:01:42Z",
		}}))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.ListVMSnapshots(context.Background(), "production-team", "vm-uid-7")
	require.NoError(t, err)
	assert.Equal(t, "production-team", workspace)
	require.Len(t, got, 1)
	assert.Equal(t, "before-upgrade", got[0].Name)
	assert.Equal(t, "available", got[0].Status)
	assert.Equal(t, uint64(1073741824), got[0].ConsumedBytes)
	assert.Equal(t, "web-1", got[0].SourceVMName)
}

func TestClient_ListVMSnapshots_nullDataIsEmpty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", nil))
	}))

	got, err := api.NewClient(srv.URL, "tok").ListVMSnapshots(context.Background(), "production-team", "vm-uid-7")
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestClient_DeleteVMSnapshot(t *testing.T) {
	t.Parallel()

	var workspace, idempotency string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/snapshots/snap-1", r.URL.Path)
		assert.Equal(t, http.MethodDelete, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		idempotency = r.Header.Get("X-Idempotency")
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "vm snapshot deletion request queued", "", map[string]any{
			"operation_id": "op-9", "vm_uid": "vm-uid-7", "name": "web-1", "action": "vm_snapshot.delete",
			"status": "queued", "events_url": "/v1/operations/op-9/events", "is_replay": false, "is_completed": false,
		}))
	}))

	got, err := api.NewClient(srv.URL, "tok").DeleteVMSnapshot(context.Background(), "production-team", "vm-uid-7", "snap-1", "key-1")
	require.NoError(t, err)
	assert.Equal(t, "production-team", workspace)
	assert.Equal(t, "key-1", idempotency)
	assert.Equal(t, "op-9", got.OperationID)
	assert.Equal(t, "vm_snapshot.delete", got.Action)
	assert.False(t, got.IsCompleted)
}

func TestClient_StopVM(t *testing.T) {
	t.Parallel()

	var workspace, idempotency string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/stop", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		idempotency = r.Header.Get("X-Idempotency")
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "vm operation queued", "", map[string]any{
			"operation_id": "op-1",
			"vm_uid":       "vm-uid-7",
			"action":       "stop",
			"status":       "queued",
		}))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.StopVM(context.Background(), "acme", "vm-uid-7", "idem-1")
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, "idem-1", idempotency)
	assert.Equal(t, "op-1", got.OperationID)
}

func TestClient_DeleteVM(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7", r.URL.Path)
		assert.Equal(t, http.MethodDelete, r.Method)
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "vm operation queued", "", map[string]any{
			"operation_id": "op-2",
			"action":       "delete",
		}))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.DeleteVM(context.Background(), "acme", "vm-uid-7", "idem-2")
	require.NoError(t, err)
	assert.Equal(t, "op-2", got.OperationID)
}

func TestClient_ExposeVMApp(t *testing.T) {
	t.Parallel()

	var workspace, idempotency string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/apps", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		idempotency = r.Header.Get("X-Idempotency")

		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"name":"openclaw","port":18789}`, string(body))

		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "vm app exposure queued", "", map[string]any{
			"operation_id": "op-3",
			"vm_uid":       "vm-uid-7",
			"vm_name":      "test-vm7",
			"status":       "queued",
			"app": map[string]any{
				"uid":      "app-1",
				"name":     "openclaw",
				"slug":     "openclaw",
				"status":   "pending",
				"port":     18789,
				"hostname": "openclaw-abc.app.stg.rumptycloud.com",
				"url":      "https://openclaw-abc.app.stg.rumptycloud.com",
			},
		}))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.ExposeVMApp(context.Background(), "acme", "vm-uid-7", api.ExposeVMAppRequest{Name: "openclaw", Port: 18789}, "idem-3")
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, "idem-3", idempotency)
	assert.Equal(t, "op-3", got.OperationID)
	assert.Equal(t, "https://openclaw-abc.app.stg.rumptycloud.com", got.App.URL)
	assert.Equal(t, 18789, got.App.Port)
}

func TestClient_ListVMs_empty(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage("[]")))
	}))

	client := api.NewClient(srv.URL, "tok")
	got, err := client.ListVMs(context.Background(), "acme")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestClient_ResizeVM(t *testing.T) {
	t.Parallel()

	var workspace, idempotency string
	var body map[string]any
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/vms/vm-uid-7/resize", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		workspace = r.Header.Get("X-Workspace-Slug")
		idempotency = r.Header.Get("X-Idempotency")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "vm resize queued", "", map[string]any{
			"operation_id": "op-3", "vm_uid": "vm-uid-7", "action": "resize", "status": "queued", "vm_status": "provisioning",
		}))
	}))

	got, err := api.NewClient(srv.URL, "tok").ResizeVM(context.Background(), "acme", "vm-uid-7", "medium", "idem-3")
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, "idem-3", idempotency)
	assert.Equal(t, map[string]any{"plan_slug": "medium"}, body)
	assert.Equal(t, "op-3", got.OperationID)
}

func TestClient_ResizeVM_errorShowsServerMessage(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusConflict, apiEnvelope(false, "vm is not available for this action", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").ResizeVM(context.Background(), "acme", "vm-uid-7", "medium", "idem-3")
	var apiErr *api.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusConflict, apiErr.StatusCode)
	assert.Equal(t, "vm is not available for this action", err.Error())
}

package commands

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestVMSnapshotRestoreHTTP(t *testing.T) {
	isolateCreds(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "acme", r.Header.Get("X-Workspace-Slug"))
		var response string
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/vms":
			response = `{"success":true,"data":[{"uid":"vm-1","slug":"web"}]}`
		case "GET /v1/vms/vm-1/snapshots":
			response = `{"success":true,"data":[{"uid":"snap-1","name":"Before Upgrade","slug":"before-upgrade","status":"available"}]}`
		case "POST /v1/vms/vm-1/snapshots/snap-1/restore":
			assert.NotEmpty(t, r.Header.Get("X-Idempotency"))
			w.WriteHeader(http.StatusAccepted)
			response = `{"success":true,"data":{"operation_id":"op-1","vm_uid":"vm-1","action":"vm_snapshot.restore","status":"queued"}}`
		case "GET /v1/operations/op-1":
			response = `{"success":true,"data":{"status":"succeeded","resource_uid":"snap-1"}}`
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)

	var out, progress bytes.Buffer
	rt := &app.Runtime{
		Config:  &config.Config{},
		Streams: term.Streams{Out: &out, ErrOut: &progress},
	}
	root := NewRoot(rt)
	root.SetArgs([]string{"--api-url", server.URL, "--token", "test-token", "--ws", "acme", "vm", "snapshot", "restore", "web", "before-upgrade", "--yes"})
	require.NoError(t, root.Execute())
	assert.Contains(t, progress.String(), "Waiting for restore")
	assert.Contains(t, out.String(), `Restored web from snapshot "Before Upgrade"`)
}

func TestVMSnapshotRestoreRequiresYesWithoutATerminal(t *testing.T) {
	isolateCreds(t)
	rt, _ := newRuntime(t, &config.Config{})
	root := NewRoot(rt)
	root.SetArgs([]string{"--token", "tok", "--ws", "acme", "vm", "snapshot", "restore", "web", "before-upgrade"})
	require.ErrorContains(t, root.Execute(), "pass --yes")
}

func TestVMSnapshotRestoreOperation(t *testing.T) {
	for _, tc := range []struct {
		name           string
		snapshotStatus string
		result         api.VMOperationResult
		polledStatus   string
		wantErr        string
	}{
		{
			name:           "queued restore fails",
			snapshotStatus: "available",
			result:         api.VMOperationResult{OperationID: "op-1", Status: "queued"},
			polledStatus:   "failed",
			wantErr:        `failed to restore web from snapshot "Backup" (operation op-1)`,
		},
		{
			name:           "already completed successfully",
			snapshotStatus: "available",
			result:         api.VMOperationResult{OperationID: "op-1", Status: "succeeded", IsCompleted: true},
		},
		{
			name:           "missing operation ID",
			snapshotStatus: "available",
			result:         api.VMOperationResult{Status: "queued"},
			wantErr:        "response did not include an operation ID",
		},
		{
			name:           "snapshot unavailable",
			snapshotStatus: "creating",
			wantErr:        "must be available to restore",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateCreds(t)
			rt, mock := newRuntime(t, &config.Config{})
			var out bytes.Buffer
			rt.Streams.Out = &out
			calls := []any{
				mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web"}}, nil),
				mock.EXPECT().ListVMSnapshots(gomock.Any(), "acme", "vm-1").Return([]api.VMSnapshot{
					{UID: "snap-1", Name: "Backup", Status: tc.snapshotStatus},
				}, nil),
			}
			if tc.snapshotStatus == "available" {
				calls = append(calls, mock.EXPECT().RestoreVMSnapshot(gomock.Any(), "acme", "vm-1", "snap-1", gomock.Any()).
					Return(tc.result, nil))
			}
			if tc.polledStatus != "" {
				calls = append(calls, mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").
					Return(api.Operation{Status: api.OperationStatus(tc.polledStatus)}, nil))
			}
			gomock.InOrder(calls...)

			root := NewRoot(rt)
			root.SetArgs([]string{"--token", "tok", "--ws", "acme", "vm", "snapshot", "restore", "web", "snap-1", "--yes"})
			err := root.Execute()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.Empty(t, out.String())
				return
			}
			require.NoError(t, err)
			assert.Contains(t, out.String(), `Restored web from snapshot "Backup"`)
		})
	}
}

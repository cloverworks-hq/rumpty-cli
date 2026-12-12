package vm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

func snapshotRuntime(t *testing.T, snapshots []api.VMSnapshot, listErr error) (*app.Runtime, *bytes.Buffer) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	target := api.VM{UID: "vm-uid-7", Slug: "test-vm8", Name: "test-vm8"}
	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{target}, nil),
		mock.EXPECT().ListVMSnapshots(gomock.Any(), "acme", "vm-uid-7").Return(snapshots, listErr),
	)
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

var testSnapshots = []api.VMSnapshot{
	{
		UID: "snap-2", VMUID: "vm-uid-7", Name: "nightly", Slug: "nightly", Status: "creating",
		CreatedAt: "2026-11-19T02:00:00Z",
	},
	{
		UID: "snap-1", VMUID: "vm-uid-7", Name: "before-upgrade", Slug: "before-upgrade", Status: "available",
		ConsumedBytes: 3 << 29, CreatedAt: "2026-11-18T12:00:00Z",
	},
}

func TestListSnapshots_printsTable(t *testing.T) {
	rt, out := snapshotRuntime(t, testSnapshots, nil)

	require.NoError(t, vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputTable))
	text := out.String()
	for _, want := range []string{"NAME", "STATUS", "SIZE", "CREATED", "UID", "before-upgrade", "available", "1.5 GiB", "snap-1", "nightly", "creating"} {
		assert.Contains(t, text, want)
	}
	assert.Less(t, bytes.Index(out.Bytes(), []byte("nightly")), bytes.Index(out.Bytes(), []byte("before-upgrade")),
		"the API order (newest first) is kept")
}

func TestListSnapshots_sizeIsADashUntilReady(t *testing.T) {
	rt, out := snapshotRuntime(t, testSnapshots[:1], nil)

	require.NoError(t, vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputTable))
	assert.Contains(t, out.String(), "—")
	assert.NotContains(t, out.String(), "0 B")
}

func TestListSnapshots_json(t *testing.T) {
	rt, out := snapshotRuntime(t, testSnapshots, nil)

	require.NoError(t, vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputJSON))
	var got []api.VMSnapshot
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, testSnapshots, got)
}

func TestListSnapshots_jsonEmptyIsAnArray(t *testing.T) {
	rt, out := snapshotRuntime(t, []api.VMSnapshot{}, nil)

	require.NoError(t, vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputJSON))
	assert.JSONEq(t, `[]`, out.String())
}

func TestListSnapshots_empty(t *testing.T) {
	rt, out := snapshotRuntime(t, []api.VMSnapshot{}, nil)

	require.NoError(t, vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputTable))
	assert.Contains(t, out.String(), "No snapshots for test-vm8.")
}

func TestListSnapshots_apiError(t *testing.T) {
	rt, _ := snapshotRuntime(t, nil, errors.New("forbidden"))

	err := vm.ListSnapshots(context.Background(), rt, "test-vm8", term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list snapshots for test-vm8")
	assert.Contains(t, err.Error(), "forbidden")
}

func TestCreateSnapshot_operationResult(t *testing.T) {
	for _, tc := range []struct {
		name       string
		result     api.VMOperationResult
		poll       []string
		requestErr error
		wantErr    string
	}{
		{
			name:   "still running",
			result: api.VMOperationResult{OperationID: "op-1", Status: "queued"},
			poll:   []string{"running", "succeeded"},
		},
		{
			name:   "successful replay",
			result: api.VMOperationResult{OperationID: "op-1", Status: "succeeded", IsReplay: true, IsCompleted: true},
		},
		{
			name:    "failed replay",
			result:  api.VMOperationResult{OperationID: "op-1", Status: "failed", IsReplay: true, IsCompleted: true},
			wantErr: `failed to create snapshot "backup" of web (operation op-1)`,
		},
		{
			name:    "operation fails",
			result:  api.VMOperationResult{OperationID: "op-1", Status: "queued"},
			poll:    []string{"failed"},
			wantErr: `failed to create snapshot "backup" of web (operation op-1)`,
		},
		{name: "missing operation ID", wantErr: "response did not include an operation ID"},
		{name: "request rejected", requestErr: errors.New("vm is not available for snapshots"), wantErr: "vm is not available for snapshots"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			find := mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web"}}, nil)
			previous := mock.EXPECT().CreateVMSnapshot(gomock.Any(), "acme", "vm-1", "backup", gomock.Not("")).After(find).Return(tc.result, tc.requestErr)
			for _, status := range tc.poll {
				previous = mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").After(previous).Return(api.Operation{Status: api.OperationStatus(status)}, nil)
			}
			var out bytes.Buffer
			rt := &app.Runtime{
				Config:    &config.Config{Workspace: "acme"},
				Streams:   term.Streams{Out: &out, ErrOut: io.Discard},
				APIClient: mock,
			}
			err := vm.CreateSnapshot(context.Background(), rt, "web", "backup")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.Empty(t, out.String())
				return
			}
			require.NoError(t, err)
			assert.Contains(t, out.String(), `Created snapshot "backup" of web`)
		})
	}
}

func snapshotDeleteRuntime(t *testing.T, snapshots []api.VMSnapshot) (*app.Runtime, *mocks.MockClientAPI, *bytes.Buffer) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	target := api.VM{UID: "vm-uid-7", Slug: "test-vm8", Name: "test-vm8"}
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{target}, nil)
	mock.EXPECT().ListVMSnapshots(gomock.Any(), "acme", "vm-uid-7").Return(snapshots, nil)
	// Progress and the result go to stderr, as for vm delete.
	errOut := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{In: &bytes.Buffer{}, Out: io.Discard, ErrOut: errOut},
		APIClient: mock,
	}, mock, errOut
}

func TestDeleteSnapshot_withYesDeletesAndWaits(t *testing.T) {
	for _, ref := range []string{"before-upgrade", "snap-1"} {
		t.Run(ref, func(t *testing.T) {
			rt, mock, out := snapshotDeleteRuntime(t, testSnapshots)
			gomock.InOrder(
				mock.EXPECT().DeleteVMSnapshot(gomock.Any(), "acme", "vm-uid-7", "snap-1", gomock.Any()).
					Return(api.VMOperationResult{OperationID: "op-9", Status: "queued"}, nil),
				mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-9").Return(api.Operation{Status: "succeeded"}, nil),
			)

			require.NoError(t, vm.DeleteSnapshot(context.Background(), rt, "test-vm8", ref, true))
			assert.Contains(t, out.String(), "Deleted snapshot before-upgrade of test-vm8")
		})
	}
}

func TestDeleteSnapshot_refusesWithoutATerminalOrYes(t *testing.T) {
	rt, _, _ := snapshotDeleteRuntime(t, testSnapshots)

	err := vm.DeleteSnapshot(context.Background(), rt, "test-vm8", "before-upgrade", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to delete snapshot before-upgrade of test-vm8")
	assert.Contains(t, err.Error(), "--yes")
}

func TestDeleteSnapshot_unknownSnapshot(t *testing.T) {
	rt, _, _ := snapshotDeleteRuntime(t, testSnapshots)

	err := vm.DeleteSnapshot(context.Background(), rt, "test-vm8", "nope", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `no snapshot "nope" on test-vm8`)
	assert.Contains(t, err.Error(), "rumpty vm snapshot ls test-vm8")
}

func TestDeleteSnapshot_sharedNameAsksForTheUID(t *testing.T) {
	twins := []api.VMSnapshot{
		{UID: "snap-a", Name: "nightly", Slug: "nightly", Status: "available"},
		{UID: "snap-b", Name: "nightly", Slug: "nightly-2", Status: "available"},
	}
	rt, _, _ := snapshotDeleteRuntime(t, twins)

	err := vm.DeleteSnapshot(context.Background(), rt, "test-vm8", "nightly", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "give the uid instead: snap-a, snap-b")
}

func TestDeleteSnapshot_failedOperation(t *testing.T) {
	rt, mock, _ := snapshotDeleteRuntime(t, testSnapshots)
	gomock.InOrder(
		mock.EXPECT().DeleteVMSnapshot(gomock.Any(), "acme", "vm-uid-7", "snap-1", gomock.Any()).
			Return(api.VMOperationResult{OperationID: "op-9", Status: "queued"}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-9").Return(api.Operation{Status: "failed"}, nil),
	)

	err := vm.DeleteSnapshot(context.Background(), rt, "test-vm8", "before-upgrade", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to delete snapshot before-upgrade of test-vm8")
}

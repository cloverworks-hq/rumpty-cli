package vm_test

import (
	"bytes"
	"context"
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

func TestStop_waitsUntilStopped(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	running := api.VM{UID: "vm-uid-7", Slug: "test-vm7", Name: "test-vm7", DisplayStatus: "running"}
	stopped := api.VM{UID: "vm-uid-7", Slug: "test-vm7", Name: "test-vm7", DisplayStatus: "stopped"}

	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{running}, nil),
		mock.EXPECT().StopVM(gomock.Any(), "acme", "vm-uid-7", gomock.Any()).Return(api.VMOperationResult{
			OperationID: "op-1",
			Action:      "stop",
		}, nil),
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{running}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "running"}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{stopped}, nil),
	)

	errOut := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{Out: io.Discard, ErrOut: errOut},
		APIClient: mock,
	}

	require.NoError(t, vm.Stop(context.Background(), rt, "test-vm7"))
	assert.Contains(t, errOut.String(), "Stopped test-vm7")
}

func TestStop_alreadyStopped(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{
		{UID: "vm-uid-7", Slug: "test-vm7", DisplayStatus: "stopped"},
	}, nil)

	errOut := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Workspace: "acme"},
		Streams:   term.Streams{ErrOut: errOut},
		APIClient: mock,
	}

	require.NoError(t, vm.Stop(context.Background(), rt, "test-vm7"))
	assert.Contains(t, errOut.String(), "test-vm7 is already stopped")
}

func TestReboot_runningVMIsRebooted(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	running := api.VM{UID: "vm-uid-7", Slug: "test-vm7", Name: "test-vm7", DisplayStatus: "running"}

	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{running}, nil),
		mock.EXPECT().RebootVM(gomock.Any(), "acme", "vm-uid-7", gomock.Any()).Return(api.VMOperationResult{
			OperationID: "op-1",
			Action:      "reboot",
		}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "running"}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{running}, nil),
	)

	errOut := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{Out: io.Discard, ErrOut: errOut},
		APIClient: mock,
	}

	require.NoError(t, vm.Reboot(context.Background(), rt, "test-vm7"))
	assert.Contains(t, errOut.String(), "Rebooted test-vm7")
	assert.NotContains(t, errOut.String(), "already")
}

func TestReboot_stoppedVMIsRefused(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{
		{UID: "vm-uid-7", Slug: "test-vm7", DisplayStatus: "stopped"},
	}, nil)

	rt := &app.Runtime{
		Config:    &config.Config{Workspace: "acme"},
		Streams:   term.Streams{ErrOut: io.Discard},
		APIClient: mock,
	}

	err := vm.Reboot(context.Background(), rt, "test-vm7")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "test-vm7 is stopped")
}

func TestReboot_noOperationID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{
			{UID: "vm-uid-7", Slug: "test-vm7", DisplayStatus: "running"},
		}, nil),
		mock.EXPECT().RebootVM(gomock.Any(), "acme", "vm-uid-7", gomock.Any()).Return(api.VMOperationResult{Action: "reboot"}, nil),
	)

	errOut := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Workspace: "acme"},
		Streams:   term.Streams{ErrOut: errOut},
		APIClient: mock,
	}

	require.NoError(t, vm.Reboot(context.Background(), rt, "test-vm7"))
	assert.Contains(t, errOut.String(), "Reboot requested for test-vm7")
	assert.NotContains(t, errOut.String(), "Rebooted")
}

func TestReboot_operationFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)

	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{
			{UID: "vm-uid-7", Slug: "test-vm7", DisplayStatus: "running"},
		}, nil),
		mock.EXPECT().RebootVM(gomock.Any(), "acme", "vm-uid-7", gomock.Any()).Return(api.VMOperationResult{OperationID: "op-1"}, nil),
		mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "failed"}, nil),
	)

	rt := &app.Runtime{
		Config:    &config.Config{Workspace: "acme"},
		Streams:   term.Streams{ErrOut: io.Discard},
		APIClient: mock,
	}

	err := vm.Reboot(context.Background(), rt, "test-vm7")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reboot failed for test-vm7")
}

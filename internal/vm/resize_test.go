package vm_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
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

func resizeVM() api.VM {
	return api.VM{UID: "vm-1", Slug: "web-1", Kind: "persistent", Status: "running", DisplayStatus: "running", PlanSlug: "small", ZoneSlug: "lag-1", DiskGiB: 40}
}

func resizePlans() []api.Plan {
	return []api.Plan{
		{Name: "Trial", Slug: "trial", Kind: "ephemeral", ZoneSlug: "lag-1", VCPU: 1, MemoryMiB: 1024, DiskGiB: 40, Available: true},
		{Name: "Small", Slug: "small", Kind: "persistent", ZoneSlug: "lag-1", VCPU: 1, MemoryMiB: 2048, DiskGiB: 20, MonthlyPriceCents: 1020, Currency: "USD", Available: true},
		{Name: "Medium", Slug: "medium", Kind: "persistent", ZoneSlug: "abv-1", VCPU: 2, MemoryMiB: 4096, DiskGiB: 80, MonthlyPriceCents: 2040, Currency: "USD", Available: true},
		{Name: "Medium", Slug: "medium", Kind: "persistent", ZoneSlug: "lag-1", VCPU: 2, MemoryMiB: 4096, DiskGiB: 80, MonthlyPriceCents: 2040, Currency: "USD", Available: true},
		{Name: "Large", Slug: "large", Kind: "persistent", ZoneSlug: "lag-1", VCPU: 4, MemoryMiB: 8192, DiskGiB: 160, Available: false},
	}
}

func resizeRuntime(t *testing.T) (*app.Runtime, *mocks.MockClientAPI, *bytes.Buffer) {
	t.Helper()
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{In: strings.NewReader(""), Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, mock, out
}

func expectFind(mock *mocks.MockClientAPI, target *api.VM) {
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{*target}, nil)
}

func TestResize_withYesResizesAndWaits(t *testing.T) {
	rt, mock, out := resizeRuntime(t)
	vmToResize := resizeVM()
	expectFind(mock, &vmToResize)
	mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Not("")).
		Return(api.VMOperationResult{OperationID: "op-1", Status: "queued"}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "succeeded"}, nil)

	require.NoError(t, vm.Resize(context.Background(), rt, "web-1", "MEDIUM", true))
	assert.Contains(t, out.String(), "Resized web-1 to medium")
	assert.NotContains(t, out.String(), "next start")
}

func TestResize_byPlanName(t *testing.T) {
	rt, mock, _ := resizeRuntime(t)
	vmToResize := resizeVM()
	expectFind(mock, &vmToResize)
	plans := resizePlans()
	plans[2].Slug, plans[3].Slug = "medium-abv", "medium-lag"
	mock.EXPECT().ListPlans(gomock.Any()).Return(plans, nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium-lag", gomock.Any()).
		Return(api.VMOperationResult{OperationID: "op-1", Status: "succeeded"}, nil)

	require.NoError(t, vm.Resize(context.Background(), rt, "web-1", "Medium", true))
}

func TestResize_stoppedVMSaysNextStart(t *testing.T) {
	rt, mock, out := resizeRuntime(t)
	target := resizeVM()
	target.Status, target.DisplayStatus = "stopped", "stopped"
	expectFind(mock, &target)
	mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Any()).
		Return(api.VMOperationResult{OperationID: "op-1", Status: "queued"}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "succeeded"}, nil)

	require.NoError(t, vm.Resize(context.Background(), rt, "web-1", "medium", true))
	assert.Contains(t, out.String(), "Resized web-1 to medium; it gets the new size on its next start")
}

func TestResize_refusedBeforeCallingResize(t *testing.T) {
	tests := map[string]struct {
		vm   func(*api.VM)
		plan string
		want string
	}{
		"smaller disk":  {plan: "small", vm: func(v *api.VM) { v.PlanSlug = "medium" }, want: "the small plan includes a 20GiB disk but web-1 already has 40GiB; disks can only grow, so choose a plan with at least 40GiB"},
		"same plan":     {plan: "Small", vm: func(v *api.VM) { v.DiskGiB = 20 }, want: "VM web-1 is already on the small plan"},
		"other kind":    {plan: "trial", want: "web-1 is a persistent VM and trial is a ephemeral plan; a VM can only move to a plan of its own kind"},
		"unknown plan":  {plan: "huge", want: `no plan "huge"; run ` + "`rumpty plans`"},
		"unavailable":   {plan: "large", want: "the large plan is not available right now"},
		"not resizable": {plan: "medium", vm: func(v *api.VM) { v.Status = "provisioning" }, want: "VM web-1 is provisioning; it must be running or stopped to be resized"},
		"other zone":    {plan: "medium", vm: func(v *api.VM) { v.ZoneSlug = "kan-1" }, want: "the medium plan is not offered in web-1's zone (kan-1)"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rt, mock, _ := resizeRuntime(t)
			target := resizeVM()
			if tc.vm != nil {
				tc.vm(&target)
			}
			expectFind(mock, &target)
			mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil).MaxTimes(1)

			err := vm.Resize(context.Background(), rt, "web-1", tc.plan, true)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestResize_showsAPIRefusal(t *testing.T) {
	rt, mock, _ := resizeRuntime(t)
	vmToResize := resizeVM()
	expectFind(mock, &vmToResize)
	mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Any()).
		Return(api.VMOperationResult{}, &api.Error{StatusCode: http.StatusBadRequest, Message: "VMs on a desktop image need a plan with at least 2 vCPU and 2048 MiB of memory."})

	err := vm.Resize(context.Background(), rt, "web-1", "medium", true)
	require.EqualError(t, err, "resize web-1: VMs on a desktop image need a plan with at least 2 vCPU and 2048 MiB of memory.")
}

func TestResize_failedOperation(t *testing.T) {
	rt, mock, _ := resizeRuntime(t)
	vmToResize := resizeVM()
	expectFind(mock, &vmToResize)
	mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Any()).
		Return(api.VMOperationResult{OperationID: "op-1", Status: "queued"}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "failed"}, nil)

	err := vm.Resize(context.Background(), rt, "web-1", "medium", true)
	require.EqualError(t, err, "resize of web-1 failed (operation op-1); check it with: rumpty vm get web-1")
}

func TestResize_refusesWithoutConfirmationWhenNotInteractive(t *testing.T) {
	rt, _, _ := resizeRuntime(t)

	err := vm.Resize(context.Background(), rt, "web-1", "medium", false)
	require.EqualError(t, err, "refusing to resize a VM without confirmation; pass --yes to skip the prompt")
}

func TestResize_needsPlan(t *testing.T) {
	rt, _, _ := resizeRuntime(t)

	err := vm.Resize(context.Background(), rt, "web-1", "  ", true)
	require.ErrorContains(t, err, "--plan is required")
	assert.True(t, config.IsUsageError(err))
}

func TestResize_nameMatchesOnlyPlansOfTheVMKind(t *testing.T) {
	rt, mock, _ := resizeRuntime(t)
	target := resizeVM()
	expectFind(mock, &target)
	plans := append(resizePlans(), api.Plan{Name: "Medium", Slug: "medium-ephemeral", Kind: "ephemeral", ZoneSlug: "lag-1", DiskGiB: 80, Available: true})
	mock.EXPECT().ListPlans(gomock.Any()).Return(plans, nil)
	mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Any()).
		Return(api.VMOperationResult{OperationID: "op-1", Status: "succeeded"}, nil)

	require.NoError(t, vm.Resize(context.Background(), rt, "web-1", "Medium", true))
}

func TestResize_ambiguousName(t *testing.T) {
	rt, mock, _ := resizeRuntime(t)
	target := resizeVM()
	expectFind(mock, &target)
	plans := resizePlans()
	plans[3].Slug = "medium-a"
	plans = append(plans, api.Plan{Name: "Medium", Slug: "medium-b", Kind: "persistent", ZoneSlug: "lag-1", DiskGiB: 80, Available: true})
	mock.EXPECT().ListPlans(gomock.Any()).Return(plans, nil)

	err := vm.Resize(context.Background(), rt, "web-1", "medium", true)
	require.EqualError(t, err, `several plans are called "medium": medium-a, medium-b; use the slug`)
}

func TestResize_operationResult(t *testing.T) {
	for name, tc := range map[string]struct {
		result api.VMOperationResult
		want   string
	}{
		"failed straight away": {api.VMOperationResult{OperationID: "op-1", Status: "failed"}, "resize of web-1 failed (operation op-1)"},
		"no operation ID":      {api.VMOperationResult{Status: "queued"}, "resize web-1: response did not include an operation ID"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, mock, _ := resizeRuntime(t)
			target := resizeVM()
			expectFind(mock, &target)
			mock.EXPECT().ListPlans(gomock.Any()).Return(resizePlans(), nil)
			mock.EXPECT().ResizeVM(gomock.Any(), "acme", "vm-1", "medium", gomock.Any()).Return(tc.result, nil)

			err := vm.Resize(context.Background(), rt, "web-1", "medium", true)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

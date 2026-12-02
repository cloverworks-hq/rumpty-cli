package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runVMGet(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out bytes.Buffer
	rt.Streams.Out = &out
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "vm", "get"}, args...))
	err := root.Execute()
	return out.String(), err
}

func testVMDetail() api.VMDetail {
	return api.VMDetail{
		VM: api.VM{
			UID: "vm-1", Name: "Web One", Slug: "web-1", Status: "running", DisplayStatus: "running",
			PlanSlug: "micro", VCPU: 1, MemoryMiB: 1024, DiskGiB: 20, ImageName: "Ubuntu 26.04 LTS",
			ZoneSlug: "olas-closet", AppPort: 3000, AppURL: "https://web-1.rumptycloud.app",
		},
		PrivateIP: "10.0.0.7", GuestUsername: "rumpty",
		Usage:     &api.VMDiskUsage{TotalBytes: 20 << 30, UsedPercent: 12.4},
		SSHKeys:   []api.SSHKey{{UID: "key-1", Name: "laptop"}},
		CreatedAt: "2026-11-29T10:00:00Z",
	}
}

func expectVM(m *mocks.MockClientAPIMockRecorder, apps []api.VMApp) {
	m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Name: "Web One", Slug: "web-1"}}, nil)
	m.GetVM(gomock.Any(), "acme", "vm-1").Return(testVMDetail(), nil)
	m.ListVMApps(gomock.Any(), "acme", "vm-1").Return(apps, nil)
}

func TestVMGet_details(t *testing.T) {
	apps := []api.VMApp{{Slug: "web", Port: 3000, Status: "active", URL: "https://web.rumptycloud.app"}}
	for _, ref := range []string{"web-1", "vm-1", "Web One"} {
		out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) { expectVM(m, apps) }, ref, "--ws", "acme")
		require.NoError(t, err, ref)
		for _, want := range []string{
			"web-1", "vm-1", "running", "micro · 1 vCPU · 1GiB · 20GiB disk", "Ubuntu 26.04 LTS",
			"LOS1 (Lagos)", "10.0.0.7", "user rumpty", "22, 8080, 3000", "12% of 20.0 GiB", "laptop",
			"web", "https://web.rumptycloud.app", "Private IP: 10.0.0.7", "App URL:    https://web-1.rumptycloud.app",
		} {
			assert.Contains(t, out, want, ref)
		}
	}
}

func TestVMGet_noApps(t *testing.T) {
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) { expectVM(m, []api.VMApp{}) }, "web-1", "--ws", "acme")
	require.NoError(t, err)
	assert.Contains(t, out, "No exposed apps")
}

func TestVMGet_json(t *testing.T) {
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) { expectVM(m, []api.VMApp{}) }, "web-1", "--ws", "acme", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"uid": "vm-1"`)
	assert.Contains(t, out, `"private_ip": "10.0.0.7"`)
	assert.Contains(t, out, `"apps": []`)
}

func TestVMGet_unknownVM(t *testing.T) {
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web-1"}}, nil)
	}, "nope", "--ws", "acme")
	require.ErrorContains(t, err, `vm "nope" not found in workspace acme`)
	assert.Empty(t, out)
}

func TestVMGet_apiError(t *testing.T) {
	_, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web-1"}}, nil)
		m.GetVM(gomock.Any(), "acme", "vm-1").Return(api.VMDetail{}, assert.AnError)
	}, "web-1", "--ws", "acme")
	require.ErrorIs(t, err, assert.AnError)
}

func TestVMGet_usageErrors(t *testing.T) {
	_, err := runVMGet(t, nil, "web-1")
	require.ErrorContains(t, err, "--ws")
	assert.True(t, config.IsUsageError(err))

	_, err = runVMGet(t, nil)
	require.ErrorContains(t, err, "accepts 1 arg(s), received 0")
}

func TestVMGet_showsNameExposedPortsAndStaleUsage(t *testing.T) {
	detail := testVMDetail()
	detail.Usage.Stale = true
	detail.Usage.SampledAt = "2026-11-29T09:00:00Z"
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web-1"}}, nil)
		m.GetVM(gomock.Any(), "acme", "vm-1").Return(detail, nil)
		m.ListVMApps(gomock.Any(), "acme", "vm-1").Return([]api.VMApp{{Slug: "api", Port: 5000, Status: "ready"}}, nil)
	}, "web-1", "--ws", "acme")
	require.NoError(t, err)
	assert.Contains(t, out, "Web One (web-1)")
	assert.Contains(t, out, "22, 8080, 3000, 5000")
	assert.Contains(t, out, "(last reported 2026-11-29T09:00:00Z)")
}

func TestVMGet_sparseVM(t *testing.T) {
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-2", Slug: "bare"}}, nil)
		m.GetVM(gomock.Any(), "acme", "vm-2").Return(api.VMDetail{VM: api.VM{UID: "vm-2", Slug: "bare", Status: "creating", ZoneSlug: "olas-closet"}}, nil)
		m.ListVMApps(gomock.Any(), "acme", "vm-2").Return([]api.VMApp{}, nil)
	}, "bare", "--ws", "acme")
	require.NoError(t, err)
	assert.Contains(t, out, "Private IP: —")
	assert.Contains(t, out, "(user root)")
	assert.Equal(t, 1, strings.Count(out, "LOS1 (Lagos)"))
}

func TestVMGet_appsError(t *testing.T) {
	out, err := runVMGet(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web-1"}}, nil)
		m.GetVM(gomock.Any(), "acme", "vm-1").Return(testVMDetail(), nil)
		m.ListVMApps(gomock.Any(), "acme", "vm-1").Return(nil, assert.AnError)
	}, "web-1", "--ws", "acme")
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

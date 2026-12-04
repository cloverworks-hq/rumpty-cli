package commands

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runAudit(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out, errOut bytes.Buffer
	rt.Streams.Out = &out
	rt.Streams.ErrOut = &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "audit"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestAuditLs_wiring(t *testing.T) {
	out, err := runAudit(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAuditLogs(gomock.Any(), &api.AuditLogQuery{
			Action: "vm.create", ResourceType: "vm", From: "2026-12-01T00:00:00Z", To: "2026-12-07T23:59:59Z", PageSize: 5,
		}).Return([]api.AuditLogEntry{{Actor: "ada", Action: "vm.create.success", Status: "successful", CreatedAt: "2026-12-02T10:15:00Z"}}, nil)
	}, "ls", "--action", "vm.create", "--resource-type", "vm", "--from", "2026-12-01", "--to", "2026-12-07", "--limit", "5")
	require.NoError(t, err)
	assert.Contains(t, out, "vm.create.success")
}

func TestAuditLs_defaultsToTwentyEntriesOfYourOwnActivity(t *testing.T) {
	_, err := runAudit(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAuditLogs(gomock.Any(), &api.AuditLogQuery{PageSize: 20}).Return(nil, nil)
	}, "ls")
	require.NoError(t, err)
}

func TestAuditLs_trailNeedsAWorkspace(t *testing.T) {
	_, err := runAudit(t, nil, "ls", "--trail")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--ws")
}

func TestAuditLs_trailWithWorkspace(t *testing.T) {
	_, err := runAudit(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAuditLogs(gomock.Any(), &api.AuditLogQuery{WorkspaceSlug: "acme", PageSize: 20}).Return(nil, nil)
	}, "ls", "--trail", "--ws", "acme")
	require.NoError(t, err)
}

func TestAuditLs_json(t *testing.T) {
	out, err := runAudit(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAuditLogs(gomock.Any(), gomock.Any()).Return([]api.AuditLogEntry{{Action: "vm.create.success"}}, nil)
	}, "ls", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"Action": "vm.create.success"`)
}

func TestAuditLs_badInput(t *testing.T) {
	for name, args := range map[string][]string{
		"bad format":   {"ls", "-o", "yaml"},
		"bad limit":    {"ls", "--limit", "0"},
		"bad from":     {"ls", "--from", "yesterday"},
		"extra arg":    {"ls", "now"},
		"unknown verb": {"nope"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runAudit(t, nil, args...)
			require.Error(t, err)
		})
	}
}

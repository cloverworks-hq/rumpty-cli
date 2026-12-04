package audit_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/audit"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func newRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "prod-team"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func testEntries() []api.AuditLogEntry {
	return []api.AuditLogEntry{
		{UID: "a-1", Actor: "ada", Action: "vm.create.success", Status: "successful", ResourceType: "vm", ResourceName: "web-1",
			IPAddress: "203.0.113.7", CreatedAt: "2026-12-02T10:15:00Z"},
		{UID: "a-2", Actor: "ak_1a2b3c", Action: "ssh_key.delete.failed", Status: "failed", ResourceType: "ssh_key", ResourceName: "\u2014",
			IPAddress: "198.51.100.4", CreatedAt: "2026-12-01T08:00:00Z"},
		{UID: "a-3", Actor: "ada", Action: "user.login.success", Status: "successful", CreatedAt: "2026-11-30T07:00:00Z"},
	}
}

func TestLs_printsEntries(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{PageSize: 20}).Return(testEntries(), nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20}, term.OutputTable))
	s := out.String()
	for _, want := range []string{"TIME", "ACTOR", "ACTION", "RESOURCE", "STATUS", "IP",
		"ada", "vm.create.success", "vm web-1", "succeeded", "203.0.113.7",
		"ak_1a2b3c", "ssh_key.delete.failed", "failed", "198.51.100.4"} {
		assert.Contains(t, s, want)
	}
	assert.NotContains(t, s, "ssh_key \u2014", "an em dash is not a resource name")
	assert.NotContains(t, s, "successful")
}

func TestLs_sendsFilters(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{
		Action: "vm.create", ResourceType: "vm",
		From: "2026-12-01T00:00:00Z", To: "2026-12-07T23:59:59Z", PageSize: 50,
	}).Return(nil, nil)
	rt, _ := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{
		Action: " vm.create ", ResourceType: "vm", From: "2026-12-01", To: "2026-12-07", Limit: 50,
	}, term.OutputTable))
}

func TestLs_trailUsesTheWorkspace(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{WorkspaceSlug: "prod-team", PageSize: 20}).Return(nil, nil)
	rt, _ := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Trail: true}, term.OutputTable))
}

func TestLs_empty(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return([]api.AuditLogEntry{}, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20}, term.OutputTable))
	assert.Contains(t, out.String(), "No audit log entries found.")
}

func TestLs_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(testEntries(), nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20}, term.OutputJSON))
	var got []map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.Len(t, got, 3)
	assert.Equal(t, "vm.create.success", got[0]["Action"])
	assert.Equal(t, "203.0.113.7", got[0]["IPAddress"])
}

func TestLs_apiError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(nil, errors.New("you do not have permission"))
	rt, out := newRuntime(mock)

	err := audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Trail: true}, term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission")
	assert.Empty(t, out.String())
}

func TestLs_rejectsBadFlagsBeforeCallingTheAPI(t *testing.T) {
	// No call is expected on the mock, so any request would fail the test.
	cases := map[string]*audit.Options{
		"limit zero":       {Limit: 0},
		"limit too big":    {Limit: 201},
		"bad from":         {Limit: 20, From: "yesterday"},
		"bad to":           {Limit: 20, To: "12/07/2026"},
		"from is after to": {Limit: 20, From: "2026-12-08", To: "2026-12-07"},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			rt, _ := newRuntime(mocks.NewMockClientAPI(gomock.NewController(t)))
			err := audit.Ls(context.Background(), rt, opts, term.OutputTable)
			require.Error(t, err)
			var usage *config.UsageError
			assert.ErrorAs(t, err, &usage)
		})
	}
}

func TestParseTime(t *testing.T) {
	got, err := audit.ParseTime("--from", "2026-12-01", false)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-01T00:00:00Z", got)

	got, err = audit.ParseTime("--to", "2026-12-07", true)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-07T23:59:59Z", got, "a --to date includes the whole day")

	got, err = audit.ParseTime("--from", "2026-12-01T10:00:00+01:00", false)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-01T09:00:00Z", got)

	got, err = audit.ParseTime("--from", "  ", false)
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = audit.ParseTime("--from", "soon", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--from must be a date")
}

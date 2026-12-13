package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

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
	rt, out, _ := newRuntimeWithErr(mock)
	return rt, out
}

func newRuntimeWithErr(mock *mocks.MockClientAPI) (rt *app.Runtime, out, errOut *bytes.Buffer) {
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "prod-team"},
		Streams:   term.Streams{Out: out, ErrOut: errOut},
		APIClient: mock,
	}, out, errOut
}

func inZone(t *testing.T, name string, offset int) {
	t.Helper()
	old := time.Local
	time.Local = time.FixedZone(name, offset)
	t.Cleanup(func() { time.Local = old })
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
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{Page: 1, PageSize: 20}).Return(testEntries(), nil, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1}, term.OutputTable))
	s := out.String()
	for _, want := range []string{"TIME (", "ACTOR", "ACTION", "RESOURCE", "STATUS", "VIA", "DETAILS", "UID",
		"ada", "vm.create", "vm web-1", "succeeded", "a-1",
		"ak_1a2b3c", "ssh_key.delete", "failed"} {
		assert.Contains(t, s, want)
	}
	assert.NotContains(t, s, "ssh_key \u2014", "an em dash is not a resource name")
	assert.NotContains(t, s, "successful")
}

func TestLs_sendsFilters(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{
		Action: "vm.create", ResourceType: "vm",
		From: "2026-12-01T00:00:00Z", To: "2026-12-07T23:59:59Z", Page: 3, PageSize: 50,
	}).Return(nil, nil, nil)
	rt, _ := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{
		Action: " vm.create ", ResourceType: "vm", From: "2026-12-01", To: "2026-12-07", Limit: 50, Page: 3,
	}, term.OutputTable))
}

func TestLs_trailUsesTheWorkspace(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), &api.AuditLogQuery{WorkspaceSlug: "prod-team", Page: 1, PageSize: 20}).Return(nil, nil, nil)
	rt, _ := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1, Trail: true}, term.OutputTable))
}

func TestLs_empty(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return([]api.AuditLogEntry{}, nil, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1}, term.OutputTable))
	assert.Contains(t, out.String(), "No audit log entries found.")
}

func TestLs_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(testEntries(), nil, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1}, term.OutputJSON))
	var got []map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.Len(t, got, 3)
	assert.Equal(t, "vm.create.success", got[0]["Action"])
	assert.Equal(t, "203.0.113.7", got[0]["IPAddress"])
}

func TestLs_apiError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(nil, nil, errors.New("you do not have permission"))
	rt, out := newRuntime(mock)

	err := audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1, Trail: true}, term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission")
	assert.Empty(t, out.String())
}

func TestLs_rejectsBadFlagsBeforeCallingTheAPI(t *testing.T) {
	// No call is expected on the mock, so any request would fail the test.
	cases := map[string]*audit.Options{
		"limit zero":       {Limit: 0, Page: 1},
		"limit too big":    {Limit: 201, Page: 1},
		"page zero":        {Limit: 20, Page: 0},
		"bad from":         {Limit: 20, Page: 1, From: "yesterday"},
		"bad to":           {Limit: 20, Page: 1, To: "12/07/2026"},
		"from is after to": {Limit: 20, Page: 1, From: "2026-12-08", To: "2026-12-07"},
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

func todayEntries() []api.AuditLogEntry {
	return []api.AuditLogEntry{
		{UID: "01a2-result", Actor: "system", ActorType: "system", Action: "vm.create.success", Status: "successful",
			Description: "Successfully created lt249-vm", ResourceType: "vm", ResourceName: "lt249-vm", CreatedAt: "2026-12-12T19:33:10Z"},
		{UID: "01a2-request", Actor: "ola", ActorType: "session", Action: "vm.create.success", Status: "successful",
			Description: "Requested to create lt249-vm", ResourceType: "vm", ResourceName: "lt249-vm",
			UserAgent: "rumpty-cli/1.0.0 (darwin; arm64)", IPAddress: "203.0.113.7", CreatedAt: "2026-12-12T19:33:02Z"},
	}
}

func newShapeEntries() []api.AuditLogEntry {
	return []api.AuditLogEntry{
		{UID: "01a2-failed", Actor: "system", ActorType: "system", Action: "database.create.failed", Status: "failed",
			ResourceType: "database", ResourceName: "orders-db", CreatedAt: "2026-12-12T19:40:00Z",
			Metadata: map[string]any{"engine": "postgres", "version": "16", "reason": "quota exceeded"}},
		{UID: "01a2-result", Actor: "system", ActorType: "system", Action: "vm.create.success", Status: "successful",
			ResourceType: "vm", ResourceName: "lt249-vm", CreatedAt: "2026-12-12T19:33:10Z",
			Metadata: map[string]any{"image": "ubuntu-24.04", "plan": "s-2vcpu-4gb", "zone": "lagos-1", "operation_id": "op-1"}},
		{UID: "01a2-request", Actor: "ola", ActorType: "session", Action: "vm.create.requested", Status: "successful",
			ResourceType: "vm", ResourceName: "lt249-vm", UserAgent: "Mozilla/5.0 (Macintosh)", CreatedAt: "2026-12-12T19:33:02Z",
			Metadata: map[string]any{"image": "ubuntu-24.04", "plan": "s-2vcpu-4gb", "size_gib": float64(80), "zone": "lagos-1"}},
	}
}

func TestLs_table(t *testing.T) {
	inZone(t, "WAT", 3600)
	cases := map[string]struct {
		entries []api.AuditLogEntry
		want    string
	}{
		"server without metadata": {todayEntries(), `
TIME (WAT)         ACTOR    ACTION      RESOURCE      STATUS      VIA      DETAILS   UID
2026-12-12 20:33   system   vm.create   vm lt249-vm   succeeded   system   —         01a2-result
2026-12-12 20:33   ola      vm.create   vm lt249-vm   requested   cli      —         01a2-request
`},
		"server with metadata": {newShapeEntries(), `
TIME (WAT)         ACTOR    ACTION            RESOURCE             STATUS      VIA       DETAILS                                    UID
2026-12-12 20:40   system   database.create   database orders-db   failed      system    quota exceeded · postgres 16               01a2-failed
2026-12-12 20:33   system   vm.create         vm lt249-vm          succeeded   system    ubuntu-24.04 · s-2vcpu-4gb · lagos-1       01a2-result
2026-12-12 20:33   ola      vm.create         vm lt249-vm          requested   console   ubuntu-24.04 · s-2vcpu-4gb · 80 GiB · l…   01a2-request
`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(tc.entries, nil, nil)
			rt, out := newRuntime(mock)

			require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1}, term.OutputTable))
			assert.Equal(t, strings.TrimPrefix(tc.want, "\n"), out.String())
		})
	}
}

func TestLs_footer(t *testing.T) {
	cases := map[string]struct {
		opts    audit.Options
		page    *api.AuditLogPage
		wantErr string
	}{
		"more pages": {
			opts:    audit.Options{Limit: 3, Page: 1, Action: "vm.create", From: "2026-12-01", Trail: true},
			page:    &api.AuditLogPage{Total: 143, Page: 1, PageSize: 3},
			wantErr: "Showing 1–3 of 143. Next: rumpty audit ls --page 2 --action vm.create --from 2026-12-01 --limit 3 --trail --ws prod-team\n",
		},
		"quotes values for the shell": {
			opts:    audit.Options{Limit: 20, Page: 1, Action: "it's odd", ResourceType: "vm"},
			page:    &api.AuditLogPage{Total: 143, Page: 1, PageSize: 3},
			wantErr: "Showing 1–3 of 143. Next: rumpty audit ls --page 2 --action 'it'\\''s odd' --resource-type vm --limit 3\n",
		},
		"default page size": {
			opts:    audit.Options{Limit: 20, Page: 2},
			page:    &api.AuditLogPage{Total: 143, Page: 2, PageSize: 20},
			wantErr: "Showing 21–23 of 143. Next: rumpty audit ls --page 3\n",
		},
		"count shrank since the fetch": {
			opts: audit.Options{Limit: 20, Page: 1},
			page: &api.AuditLogPage{Total: 2, Page: 1, PageSize: 20},
		},
		"last page": {
			opts:    audit.Options{Limit: 20, Page: 8},
			page:    &api.AuditLogPage{Total: 143, Page: 8, PageSize: 20},
			wantErr: "Showing 141–143 of 143.\n",
		},
		"everything fits": {
			opts: audit.Options{Limit: 20, Page: 1},
			page: &api.AuditLogPage{Total: 3, Page: 1, PageSize: 20},
		},
		"older server": {
			opts: audit.Options{Limit: 3, Page: 1},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(testEntries(), tc.page, nil)
			rt, out, errOut := newRuntimeWithErr(mock)

			require.NoError(t, audit.Ls(context.Background(), rt, &tc.opts, term.OutputTable))
			assert.Equal(t, strings.TrimSpace(tc.wantErr), strings.TrimSpace(errOut.String()))
			assert.NotContains(t, out.String(), "Showing")
		})
	}
}

func TestLs_pagePastTheEnd(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return([]api.AuditLogEntry{}, &api.AuditLogPage{Total: 143, Page: 9, PageSize: 20}, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 9}, term.OutputTable))
	assert.Equal(t, "No audit log entries on page 9; there are 143 in all.\n", out.String())
}

func TestLs_jsonHasNoFooter(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return(testEntries(), &api.AuditLogPage{Total: 143, Page: 1, PageSize: 3}, nil)
	rt, out, errOut := newRuntimeWithErr(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 3, Page: 1}, term.OutputJSON))
	var got []map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Len(t, got, 3)
	assert.Empty(t, errOut.String())
}

func TestLs_timeHeaderShowsTheZone(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	require.NoError(t, err)
	old := time.Local
	time.Local = london
	t.Cleanup(func() { time.Local = old })

	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListAuditLogs(gomock.Any(), gomock.Any()).Return([]api.AuditLogEntry{
		{UID: "winter", Action: "vm.delete.success", Status: "successful", CreatedAt: "2026-12-02T10:15:00Z"},
		{UID: "summer", Action: "vm.create.success", Status: "successful", CreatedAt: "2026-08-02T10:15:00Z"},
	}, nil, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Ls(context.Background(), rt, &audit.Options{Limit: 20, Page: 1}, term.OutputTable))
	lines := strings.Split(out.String(), "\n")
	assert.True(t, strings.HasPrefix(lines[0], "TIME (GMT)"), lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "2026-12-02 10:15   "), lines[1])
	assert.True(t, strings.HasPrefix(lines[2], "2026-08-02 11:15 BST"), lines[2])
}

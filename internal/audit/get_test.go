package audit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/audit"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func getEntry() *api.AuditLogEntry {
	return &api.AuditLogEntry{
		UID: "01a2-request", UserUID: "u-1", WorkspaceUID: "w-1", Description: "Requested to create lt249-vm",
		Actor: "ola", ActorType: "session", Status: "successful", Action: "vm.create.requested", Severity: "info",
		ResourceName: "lt249-vm", ResourceUID: "vm-1", Category: "compute", ResourceType: "vm",
		IPAddress: "203.0.113.7", UserAgent: "rumpty-cli/1.0.0 (darwin; arm64)", StatusCode: 202,
		Metadata:  map[string]any{"plan": "s-2vcpu-4gb", "operation_id": "op-1"},
		CreatedAt: "2026-12-12T19:33:02Z",
	}
}

func TestGet_found(t *testing.T) {
	inZone(t, "WAT", 3600)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "", "01a2-request").Return(getEntry(), nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Get(context.Background(), rt, " 01a2-request ", false, term.OutputTable))
	assert.Equal(t, `UID:            01a2-request
Time:           2026-12-12 20:33:02 WAT
Action:         vm.create.requested
Status:         requested
Description:    Requested to create lt249-vm
Actor:          ola
Actor type:     session
Via:            cli
Resource:       vm lt249-vm
Resource UID:   vm-1
Category:       compute
Severity:       info
IP address:     203.0.113.7
User agent:     rumpty-cli/1.0.0 (darwin; arm64)
HTTP status:    202
User UID:       u-1
Workspace UID:  w-1
Metadata:
  operation_id: op-1
  plan:         s-2vcpu-4gb
`, out.String())
}

func TestGet_noMetadata(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "", "a-1").Return(&api.AuditLogEntry{UID: "a-1"}, nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Get(context.Background(), rt, "a-1", false, term.OutputTable))
	assert.Contains(t, out.String(), "HTTP status:    -\n")
	assert.Contains(t, out.String(), "Metadata:       -\n")
}

func TestGet_trailUsesTheWorkspace(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "prod-team", "a-1").Return(getEntry(), nil)
	rt, _ := newRuntime(mock)

	require.NoError(t, audit.Get(context.Background(), rt, "a-1", true, term.OutputTable))
}

func TestGet_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "", "01a2-request").Return(getEntry(), nil)
	rt, out := newRuntime(mock)

	require.NoError(t, audit.Get(context.Background(), rt, "01a2-request", false, term.OutputJSON))
	var got map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, "vm.create.requested", got["Action"])
	assert.Equal(t, map[string]any{"plan": "s-2vcpu-4gb", "operation_id": "op-1"}, got["Metadata"])
}

func TestGet_notFound(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "", "missing").Return(nil, &api.Error{StatusCode: http.StatusNotFound, Message: "404 Not Found"})
	rt, out := newRuntime(mock)

	err := audit.Get(context.Background(), rt, "missing", false, term.OutputTable)
	require.EqualError(t, err, "audit entry missing not found")
	assert.Empty(t, out.String())
}

func TestGet_otherErrorsPassThrough(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetAuditLog(gomock.Any(), "prod-team", "a-1").Return(nil, &api.Error{StatusCode: http.StatusForbidden, Message: "you do not have permission"})
	rt, _ := newRuntime(mock)

	err := audit.Get(context.Background(), rt, "a-1", true, term.OutputTable)
	require.EqualError(t, err, "you do not have permission")
}

func TestGet_blankUID(t *testing.T) {
	rt, _ := newRuntime(mocks.NewMockClientAPI(gomock.NewController(t)))
	require.Error(t, audit.Get(context.Background(), rt, "  ", false, term.OutputTable))
}

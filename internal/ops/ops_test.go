package ops_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/ops"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func runtime(mock *mocks.MockClientAPI, out io.Writer) *app.Runtime {
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{In: strings.NewReader(""), Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}
}

func opAt(id, action, status string, age time.Duration) api.Operation {
	return api.Operation{UID: id, Action: action, Status: api.OperationStatus(status), ResourceType: "vm", ResourceName: "web-1",
		CreatedAt: time.Now().Add(-age).UTC().Format(time.RFC3339)}
}

func TestList_limits(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListOperations(gomock.Any(), "acme").Return([]api.Operation{
		opAt("op-3", "delete", "running", 2*time.Minute),
		opAt("op-2", "start", "succeeded", 3*time.Hour),
		opAt("op-1", "expose", "failed", 50*time.Hour),
	}, nil)
	out := &bytes.Buffer{}
	require.NoError(t, ops.List(context.Background(), runtime(mock, out), 2, term.OutputTable))
	got := out.String()
	// The "2 of 3; use --limit" hint is a summary line, shown only on a terminal.
	for _, want := range []string{"ID", "ACTION", "RESOURCE", "op-3", "delete", "vm web-1", "2m ago", "op-2", "3h ago"} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, got, "op-1")
}

func TestList_emptyAndJSON(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListOperations(gomock.Any(), "acme").Return([]api.Operation{}, nil)
	out := &bytes.Buffer{}
	require.NoError(t, ops.List(context.Background(), runtime(mock, out), 20, term.OutputTable))
	assert.Contains(t, out.String(), "No operations in acme.")

	mock.EXPECT().ListOperations(gomock.Any(), "acme").Return([]api.Operation{opAt("op-1", "start", "succeeded", time.Hour)}, nil)
	out.Reset()
	require.NoError(t, ops.List(context.Background(), runtime(mock, out), 20, term.OutputJSON))
	var decoded []api.Operation
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	require.Len(t, decoded, 1)
	assert.Equal(t, "op-1", decoded[0].UID)
}

func TestGet_showsTimings(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	op := opAt("op-9", "delete", "succeeded", 10*time.Minute)
	op.StartedAt = "2026-12-05T10:00:00Z"
	op.FinishedAt = "2026-12-05T10:01:30Z"
	mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-9").Return(op, nil)
	out := &bytes.Buffer{}
	require.NoError(t, ops.Get(context.Background(), runtime(mock, out), " op-9 ", term.OutputTable))
	for _, want := range []string{"ID:", "op-9", "Action:", "delete", "Resource:", "vm web-1", "Created:", "10m ago", "Took:", "1m30s"} {
		assert.Contains(t, out.String(), want)
	}
}

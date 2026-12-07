package db_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func newCreateRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "ws-1"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func queuedDB(name, status string) api.DatabaseOperationResult {
	return api.DatabaseOperationResult{
		OperationID: "op-1",
		Status:      "queued",
		Database:    api.Database{UID: "db-1", Name: name, Status: status},
	}
}

func TestCreate_queuesDatabase(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	req := api.CreateDatabaseRequest{
		Name:     "prod-db",
		Engine:   "postgres",
		Version:  "17",
		PlanSlug: "playground",
	}
	gomock.InOrder(
		mock.EXPECT().CreateDatabase(gomock.Any(), "ws-1", &req, gomock.Any()).Return(queuedDB("prod-db", "provisioning"), nil),
		mock.EXPECT().GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
	)
	rt, out := newCreateRuntime(mock)

	require.NoError(t, db.Create(context.Background(), rt, "prod-db", "postgres", "17", "playground", "", false))
	assert.Contains(t, out.String(), "Created database prod-db")
}

func TestCreate_trimsInputs(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	req := api.CreateDatabaseRequest{
		Name:     "prod-db",
		Engine:   "mysql",
		Version:  "8.0",
		PlanSlug: "seed",
	}
	gomock.InOrder(
		mock.EXPECT().CreateDatabase(gomock.Any(), "ws-1", &req, gomock.Any()).Return(queuedDB("prod-db", "provisioning"), nil),
		mock.EXPECT().GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
	)
	rt, out := newCreateRuntime(mock)

	require.NoError(t, db.Create(context.Background(), rt, "  prod-db  ", " MySQL ", " 8.0 ", " seed ", "", false))
	assert.Contains(t, out.String(), "Created database prod-db")
}

func TestCreate_emptyName(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	rt, _ := newCreateRuntime(mock)

	err := db.Create(context.Background(), rt, "   ", "postgres", "16", "playground", "", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "name is required")
}

func TestCreate_missingEngineVersionPlan(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	rt, _ := newCreateRuntime(mock)

	for _, tc := range []struct{ engine, version, plan string }{
		{"", "16", "seed"},
		{"postgres", "", "seed"},
		{"postgres", "16", ""},
	} {
		err := db.Create(context.Background(), rt, "prod-db", tc.engine, tc.version, tc.plan, "", false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "required")
	}
}

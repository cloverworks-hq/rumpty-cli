package db_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func newRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "ws-1"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func TestList_printsDatabases(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{
		{Slug: "prod-db", Status: "ready", Engine: "postgres", Version: "16", PlanSlug: "seed", PublicAccess: true},
		{Slug: "cache", Status: "provisioning", Engine: "redis", Version: "", PlanSlug: "playground", PublicAccess: false},
	}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, db.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	for _, want := range []string{
		"NAME", "STATUS", "ENGINE", "VERSION", "PUBLIC",
		"prod-db", "ready", "postgres", "16", "true",
		"cache", "provisioning", "redis", "-", "false",
	} {
		assert.Contains(t, s, want)
	}
}

func TestList_empty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, db.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "No databases in ws-1.")
	assert.NotContains(t, s, "NAME")
}

func TestList_json(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{
		{UID: "db-1", Slug: "prod-db", Status: "ready", Engine: "postgres", Version: "16", PublicAccess: true},
	}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, db.List(context.Background(), rt, term.OutputJSON))
	var got []api.Database
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.Len(t, got, 1)
	assert.Equal(t, "prod-db", got[0].Slug)
	assert.True(t, got[0].PublicAccess)
}

func TestList_apiError(t *testing.T) {
	ctrl := gomock.NewController(t)
	unauthorized := errors.New("unauthorized")
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "ws-1").Return(nil, unauthorized)

	rt, out := newRuntime(mock)

	require.ErrorIs(t, db.List(context.Background(), rt, term.OutputTable), unauthorized)
	assert.Empty(t, out.String())
}

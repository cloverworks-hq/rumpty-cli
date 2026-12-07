package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runDB(t *testing.T, setup func(m *mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	root := NewRoot(rt)
	root.SetArgs(append([]string{"--token", "tok", "db"}, args...))
	root.SetOut(out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

func expectDBCreate(req *api.CreateDatabaseRequest) func(m *mocks.MockClientAPIMockRecorder) {
	return func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.CreateDatabase(gomock.Any(), "ws-1", req, gomock.Any()).
				Return(api.DatabaseOperationResult{
					OperationID: "op-1",
					Status:      "queued",
					Database:    api.Database{UID: "db-1", Name: req.Name, Status: "provisioning"},
				}, nil),
			m.GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
		)
	}
}

func TestDBCreate_createsAndWaits(t *testing.T) {
	out, err := runDB(t, expectDBCreate(&api.CreateDatabaseRequest{
		Name:     "prod-db",
		Engine:   "postgres",
		Version:  "16",
		PlanSlug: "seed",
	}), "create", "prod-db", "--engine", "postgres", "--version", "16", "--plan", "seed", "--ws", "ws-1")
	require.NoError(t, err)
	assert.Contains(t, out, "Created database prod-db")
	assert.Contains(t, out, "rumpty db info prod-db")
}

func TestDBCreate_publicFlag(t *testing.T) {
	out, err := runDB(t, expectDBCreate(&api.CreateDatabaseRequest{
		Name:         "cache",
		Engine:       "redis",
		Version:      "7",
		PlanSlug:     "playground",
		PublicAccess: true,
	}), "create", "cache", "--engine", "redis", "--version", "7", "--plan", "playground", "--public", "--ws", "ws-1")
	require.NoError(t, err)
	assert.Contains(t, out, "Created database cache")
}

func TestDBList_printsDatabases(t *testing.T) {
	out, err := runDB(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{
			{Slug: "prod-db", Status: "ready", Engine: "postgres", Version: "16", PublicAccess: true},
			{Slug: "cache", Status: "provisioning", Engine: "redis", Version: "", PublicAccess: false},
		}, nil)
	}, "ls", "--ws", "ws-1")
	require.NoError(t, err)

	for _, want := range []string{
		"NAME", "STATUS", "ENGINE", "VERSION", "PUBLIC",
		"prod-db", "postgres", "16", "true",
		"cache", "redis", "-", "false",
	} {
		assert.Contains(t, out, want)
	}
}

func TestDBList_json(t *testing.T) {
	out, err := runDB(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{
			{UID: "db-1", Slug: "prod-db", Status: "ready", Engine: "postgres", PublicAccess: true},
		}, nil)
	}, "ls", "--ws", "ws-1", "-o", "json")
	require.NoError(t, err)
	assert.True(t, json.Valid([]byte(out)), out)
	assert.Contains(t, out, `"slug": "prod-db"`)
	assert.Contains(t, out, `"public_access": true`)
}

func TestDBList_empty(t *testing.T) {
	out, err := runDB(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabases(gomock.Any(), "ws-1").Return([]api.Database{}, nil)
	}, "ls", "--ws", "ws-1")
	require.NoError(t, err)
	assert.Contains(t, out, "No databases in ws-1.")
}

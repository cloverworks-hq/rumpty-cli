package db_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestListSnapshots_tableEmptyAndJSON(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil).AnyTimes()
	expires := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	gomock.InOrder(
		mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").Return([]api.DatabaseSnapshot{
			{UID: "s-1", Name: "before-migration", Status: "available", ConsumedBytes: 50 << 20, CreatedAt: time.Now()},
			{UID: "s-2", Name: "daily", Status: "available", Automatic: true, ExpiresAt: &expires, CreatedAt: time.Now()},
		}, nil),
		mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").Return([]api.DatabaseSnapshot{}, nil),
		mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").Return([]api.DatabaseSnapshot{{UID: "s-1", Name: "x"}}, nil),
	)

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))
	require.NoError(t, db.ListSnapshots(context.Background(), rt, "prod-db", term.OutputTable))
	for _, want := range []string{"NAME", "before-migration", "50.0 MiB", "manual", "daily, expires Dec 12"} {
		assert.Contains(t, out.String(), want)
	}

	out.Reset()
	require.NoError(t, db.ListSnapshots(context.Background(), rt, "prod-db", term.OutputTable))
	assert.Contains(t, out.String(), "No snapshots of prod-db. Take one with: rumpty db snapshot create prod-db")

	out.Reset()
	require.NoError(t, db.ListSnapshots(context.Background(), rt, "prod-db", term.OutputJSON))
	var got []api.DatabaseSnapshot
	require.NoError(t, json.Unmarshal(out.Bytes()[strings.Index(out.String(), "["):], &got))
	assert.Equal(t, "s-1", got[0].UID)
}

func TestCreateSnapshot_defaultNameWaitsUntilAvailable(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil)
	var name string
	mock.EXPECT().CreateDatabaseSnapshot(gomock.Any(), "prod-team", "db-1", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _, n, _ string) (api.DatabaseSnapshotOperation, error) {
			name = n
			return api.DatabaseSnapshotOperation{OperationID: "op-1"}, nil
		})
	mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").
		DoAndReturn(func(context.Context, string, string) ([]api.DatabaseSnapshot, error) {
			return []api.DatabaseSnapshot{{Name: name, Status: "available"}}, nil
		})

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))
	require.NoError(t, db.CreateSnapshot(context.Background(), rt, "prod-db", ""))
	assert.Regexp(t, `^prod-db-\d{8}-\d{4}$`, name)
	assert.Contains(t, out.String(), "Took snapshot "+name+" of prod-db")
}

func TestCreateSnapshot_reportsFailure(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil)
	mock.EXPECT().CreateDatabaseSnapshot(gomock.Any(), "prod-team", "db-1", "before-migration", gomock.Any()).Return(api.DatabaseSnapshotOperation{OperationID: "op-1"}, nil)
	mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").Return([]api.DatabaseSnapshot{{Name: "before-migration", Status: "failed"}}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))
	err := db.CreateSnapshot(context.Background(), rt, "prod-db", " before-migration ")
	require.ErrorContains(t, err, "snapshot before-migration of prod-db failed")
}

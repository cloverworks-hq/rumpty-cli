package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
)

func restoreSetup(t *testing.T, snaps []api.DatabaseSnapshot) *mocks.MockClientAPI {
	t.Helper()
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil)
	mock.EXPECT().ListDatabaseSnapshots(gomock.Any(), "prod-team", "db-1").Return(snaps, nil)
	return mock
}

var goodSnap = api.DatabaseSnapshot{UID: "s-1", Name: "before-migration", Slug: "before-migration", Status: "available"}

func TestRestoreSnapshot_refusesWithoutYesWhenNotInteractive(t *testing.T) {
	mock := restoreSetup(t, []api.DatabaseSnapshot{goodSnap})
	// No RestoreDatabaseSnapshot expectation: calling it fails the test.
	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))
	err := db.RestoreSnapshot(context.Background(), rt, "prod-db", "before-migration", false)
	require.ErrorContains(t, err, "refusing to restore prod-db without confirmation; pass --yes")
}

func TestRestoreSnapshot_withYesRestoresAndWaits(t *testing.T) {
	mock := restoreSetup(t, []api.DatabaseSnapshot{goodSnap})
	mock.EXPECT().RestoreDatabaseSnapshot(gomock.Any(), "prod-team", "db-1", "s-1", gomock.Any()).Return(api.DatabaseSnapshotOperation{OperationID: "op-1"}, nil)
	busy, ready := testDatabase(), testDatabase()
	busy.Status = "provisioning"
	gomock.InOrder(
		mock.EXPECT().GetDatabase(gomock.Any(), "prod-team", "db-1").Return(busy, nil),
		mock.EXPECT().GetDatabase(gomock.Any(), "prod-team", "db-1").Return(ready, nil),
	)
	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))
	require.NoError(t, db.RestoreSnapshot(context.Background(), rt, "prod-db", "s-1", true))
	assert.Contains(t, out.String(), "Restored prod-db from before-migration")
}

func TestRestoreSnapshot_unknownAndAmbiguous(t *testing.T) {
	mock := restoreSetup(t, []api.DatabaseSnapshot{goodSnap})
	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))
	require.ErrorContains(t, db.RestoreSnapshot(context.Background(), rt, "prod-db", "nope", true), `no snapshot "nope" of prod-db`)

	dup := goodSnap
	dup.UID = "s-2"
	mock = restoreSetup(t, []api.DatabaseSnapshot{goodSnap, dup})
	rt, _ = newDeleteRuntime(t, mock, strings.NewReader(""))
	require.ErrorContains(t, db.RestoreSnapshot(context.Background(), rt, "prod-db", "before-migration", true), "2 snapshots of prod-db are named")
}

func TestRestoreSnapshot_reportsFailure(t *testing.T) {
	mock := restoreSetup(t, []api.DatabaseSnapshot{goodSnap})
	mock.EXPECT().RestoreDatabaseSnapshot(gomock.Any(), "prod-team", "db-1", "s-1", gomock.Any()).Return(api.DatabaseSnapshotOperation{OperationID: "op-1"}, nil)
	failed := testDatabase()
	failed.Status = "failed"
	mock.EXPECT().GetDatabase(gomock.Any(), "prod-team", "db-1").Return(failed, nil)
	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))
	require.ErrorContains(t, db.RestoreSnapshot(context.Background(), rt, "prod-db", "before-migration", true), "restore of prod-db failed")
}

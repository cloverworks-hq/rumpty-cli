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

func expectRotatableDB(m *mocks.MockClientAPIMockRecorder) {
	m.ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil)
}

func TestRotatePassword_refusesWithoutConfirmationWhenNotInteractive(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectRotatableDB(mock.EXPECT())

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.RotatePassword(context.Background(), rt, "prod-db", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--yes")
}

func TestRotatePassword_refusesNonPostgres(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	d := testDatabase()
	d.Engine = "mysql"
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{d}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.RotatePassword(context.Background(), rt, "prod-db", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PostgreSQL")
}

func TestRotatePassword_refusesWhenNotReady(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	d := testDatabase()
	d.Status = "provisioning"
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{d}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.RotatePassword(context.Background(), rt, "prod-db", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ready")
}

func TestRotatePassword_withYesRotatesAndPrintsNewPasswordOnce(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectRotatableDB(mock.EXPECT())
	mock.EXPECT().RotateDatabasePassword(gomock.Any(), "prod-team", "db-1", gomock.Any()).Return(api.DatabaseOperationResult{
		OperationID: "op-1",
		Database:    testDatabase(),
	}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "prod-team", "op-1").Return(api.Operation{
		UID:    "op-1",
		Status: "succeeded",
	}, nil)
	mock.EXPECT().GetDatabaseCredentials(gomock.Any(), "prod-team", "db-1").Return(testCredentials(), nil)

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, db.RotatePassword(context.Background(), rt, "prod-db", true))
	assert.Contains(t, out.String(), "Rotated password for prod-db")
	assert.Equal(t, 1, strings.Count(out.String(), "s3cret-pass"))
}

func TestRotatePassword_operationFailedKeepsOldPassword(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectRotatableDB(mock.EXPECT())
	mock.EXPECT().RotateDatabasePassword(gomock.Any(), "prod-team", "db-1", gomock.Any()).Return(api.DatabaseOperationResult{
		OperationID: "op-1",
		Database:    testDatabase(),
	}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "prod-team", "op-1").Return(api.Operation{
		UID:    "op-1",
		Status: "failed",
	}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.RotatePassword(context.Background(), rt, "prod-db", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "old password still works")
}

func TestRotatePassword_notFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.RotatePassword(context.Background(), rt, "prod-db", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

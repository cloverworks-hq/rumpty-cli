package db_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/db"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func testCredentials() api.DatabaseCredentials {
	return api.DatabaseCredentials{
		Username:                 "db_user",
		Password:                 "s3cret-pass",
		ConnectionString:         "postgres://db_user:s3cret-pass@db-1.rumpty.cloud:5432/app",
		InternalConnectionString: "postgres://db_user:s3cret-pass@10.0.0.3:5432/app",
		CACertificate:            "-----BEGIN CERTIFICATE-----",
	}
}

func expectInfoDB(m *mocks.MockClientAPIMockRecorder) {
	m.ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{testDatabase()}, nil)
	m.GetDatabase(gomock.Any(), "prod-team", "db-1").Return(testDatabase(), nil)
}

func TestInfo_showsDatabaseAndHidesCredentials(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectInfoDB(mock.EXPECT())

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, db.Info(context.Background(), rt, "prod-db", false, term.OutputTable))
	assert.Contains(t, out.String(), "prod-db")
	assert.Contains(t, out.String(), "postgres")
	assert.Contains(t, out.String(), "--show-password")
	assert.NotContains(t, out.String(), "s3cret-pass")
}

func TestInfo_showPasswordRevealsCredentials(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectInfoDB(mock.EXPECT())
	mock.EXPECT().GetDatabaseCredentials(gomock.Any(), "prod-team", "db-1").Return(testCredentials(), nil)

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, db.Info(context.Background(), rt, "prod-db", true, term.OutputTable))
	assert.Contains(t, out.String(), "db_user")
	assert.Contains(t, out.String(), "s3cret-pass")
	assert.Contains(t, out.String(), "postgres://db_user:s3cret-pass@db-1.rumpty.cloud:5432/app")
	assert.NotContains(t, out.String(), "--show-password")
}

func TestInfo_jsonOmitsCredentialsUnlessAsked(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectInfoDB(mock.EXPECT())

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, db.Info(context.Background(), rt, "db-1", false, term.OutputJSON))

	var payload struct {
		Database    api.Database             `json:"database"`
		Credentials *api.DatabaseCredentials `json:"credentials"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &payload))
	assert.Equal(t, "db-1", payload.Database.UID)
	assert.Nil(t, payload.Credentials)
}

func TestInfo_jsonWithShowPasswordCarriesCredentials(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	expectInfoDB(mock.EXPECT())
	mock.EXPECT().GetDatabaseCredentials(gomock.Any(), "prod-team", "db-1").Return(testCredentials(), nil)

	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, db.Info(context.Background(), rt, "db-1", true, term.OutputJSON))

	var payload struct {
		Database    api.Database             `json:"database"`
		Credentials *api.DatabaseCredentials `json:"credentials"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &payload))
	require.NotNil(t, payload.Credentials)
	assert.Equal(t, "db_user", payload.Credentials.Username)
}

func TestInfo_notFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{}, nil)

	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := db.Info(context.Background(), rt, "prod-db", false, term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

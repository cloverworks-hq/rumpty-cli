package commands

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func TestDBLs_printsDatabases(t *testing.T) {
	database := api.Database{
		UID:           "db-1",
		Name:          "prod-db",
		Slug:          "prod-db",
		Engine:        "postgresql",
		Version:       "17",
		Status:        "running",
		DisplayStatus: "running",
		ZoneSlug:      "olas-closet",
		StorageGiB:    20,
	}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"table", []string{"ls"}, "prod-db"},
		{"table columns", []string{"ls"}, "STORAGE"},
		{"storage", []string{"ls"}, "20 GiB"},
		{"json", []string{"ls", "-o", "json"}, `"name": "prod-db"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListDatabases(gomock.Any(), "prod-team").Return([]api.Database{database}, nil)
			rt, _ := newRuntime(t, &config.Config{Token: "tok", Workspace: "prod-team"})
			rt.APIClient = mock
			var out bytes.Buffer
			rt.Streams.Out = &out

			cmd := newDBCmd(rt)
			cmd.SetArgs(tt.args)
			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), tt.want)
		})
	}
}

func TestDBLs_usageErrorsDoNotCallTheAPI(t *testing.T) {
	loggedIn := config.Config{Token: "tok", Workspace: "prod-team"}
	tests := []struct {
		name    string
		cfg     config.Config
		args    []string
		wantErr string
	}{
		{"argument", loggedIn, []string{"ls", "extra"}, "unknown command"},
		{"output format", loggedIn, []string{"ls", "-o", "yaml"}, "yaml"},
		{"not logged in", config.Config{Workspace: "prod-team"}, []string{"ls"}, "login"},
		{"without workspace", config.Config{Token: "tok"}, []string{"ls"}, "workspace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, _ := newRuntime(t, &tt.cfg)
			cmd := newDBCmd(rt)
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			require.ErrorContains(t, cmd.Execute(), tt.wantErr)
		})
	}
}

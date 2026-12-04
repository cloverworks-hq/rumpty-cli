package commands

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func TestVolumeRead_commandsAreConnected(t *testing.T) {
	vol := api.Volume{UID: "vol-1", Name: "data", Slug: "data", Status: "available", SizeGiB: 20}
	tests := []struct {
		name string
		args []string
		get  bool
		want string
	}{
		{"ls table", []string{"ls"}, false, "NAME"},
		{"ls json", []string{"ls", "-o", "json"}, false, `"name": "data"`},
		{"get details", []string{"get", "data"}, true, "Name:"},
		{"get json", []string{"get", "data", "-o", "json"}, true, `"name": "data"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, mock := newRuntime(t, &config.Config{Token: "tok", Workspace: "prod-team"})
			mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{vol}, nil)
			if tt.get {
				mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-1").Return(vol, nil)
			}
			var out bytes.Buffer
			rt.Streams.Out = &out

			cmd := newVolumeCmd(rt)
			cmd.SetArgs(tt.args)

			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), tt.want)
		})
	}
}

func TestVolumeRead_usageErrorsDoNotCallTheAPI(t *testing.T) {
	loggedIn := config.Config{Token: "tok", Workspace: "prod-team"}
	tests := []struct {
		name    string
		cfg     config.Config
		args    []string
		wantErr string
	}{
		{"ls with an argument", loggedIn, []string{"ls", "extra"}, "extra"},
		{"ls bad output format", loggedIn, []string{"ls", "-o", "yaml"}, "yaml"},
		{"ls not logged in", config.Config{Workspace: "prod-team"}, []string{"ls"}, "login"},
		{"ls without a workspace", config.Config{Token: "tok"}, []string{"ls"}, "workspace"},
		{"get without a name", loggedIn, []string{"get"}, "missing volume name"},
		{"get with two names", loggedIn, []string{"get", "a", "b"}, `unexpected argument "b"`},
		{"get bad output format", loggedIn, []string{"get", "data", "-o", "yaml"}, "yaml"},
		{"get not logged in", config.Config{Workspace: "prod-team"}, []string{"get", "data"}, "login"},
		{"get without a workspace", config.Config{Token: "tok"}, []string{"get", "data"}, "workspace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := tt.cfg
			// A mock with no expectations fails the test on any API call.
			rt, _ := newRuntime(t, &cfg)

			cmd := newVolumeCmd(rt)
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)

			require.ErrorContains(t, cmd.Execute(), tt.wantErr)
		})
	}
}

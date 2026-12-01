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

func TestK8sCreate_rejectsWorkerCountOutsideRange(t *testing.T) {
	for _, n := range []string{"0", "-1", "4"} {
		t.Run(n, func(t *testing.T) {
			_, err := runLB(t, nil, "k8s", "create", "staging", "--workers", n)
			require.Error(t, err)
			assert.True(t, config.IsUsageError(err), err)
			assert.Contains(t, err.Error(), "--workers must be between 1 and 3")
		})
	}
}

func TestK8sRead_commandsAreConnected(t *testing.T) {
	cluster := api.Cluster{UID: "k8s-1", Name: "staging", Slug: "staging", Status: "running"}
	tests := []struct {
		name string
		args []string
		get  bool
		want string
	}{
		{"ls table", []string{"ls"}, false, "NAME"},
		{"ls json", []string{"ls", "-o", "json"}, false, `"name": "staging"`},
		{"get details", []string{"get", "staging"}, true, "Name:"},
		{"get json", []string{"get", "staging", "-o", "json"}, true, `"name": "staging"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{cluster}, nil)
			if tt.get {
				mock.EXPECT().GetCluster(gomock.Any(), "prod-team", "k8s-1").Return(cluster, nil)
			}
			rt, _ := newRuntime(t, &config.Config{Token: "tok", Workspace: "prod-team"})
			rt.APIClient = mock
			var out bytes.Buffer
			rt.Streams.Out = &out

			cmd := newK8sCmd(rt)
			cmd.SetArgs(tt.args)

			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), tt.want)
		})
	}
}

func TestK8sRead_usageErrorsDoNotCallTheAPI(t *testing.T) {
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
		{"get without a name", loggedIn, []string{"get"}, "missing cluster name"},
		{"get with two names", loggedIn, []string{"get", "a", "b"}, `unexpected argument "b"`},
		{"get bad output format", loggedIn, []string{"get", "staging", "-o", "yaml"}, "yaml"},
		{"get not logged in", config.Config{Workspace: "prod-team"}, []string{"get", "staging"}, "login"},
		{"get without a workspace", config.Config{Token: "tok"}, []string{"get", "staging"}, "workspace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := tt.cfg
			// A mock with no expectations fails the test on any API call.
			rt, _ := newRuntime(t, &cfg)

			cmd := newK8sCmd(rt)
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)

			require.ErrorContains(t, cmd.Execute(), tt.wantErr)
		})
	}
}

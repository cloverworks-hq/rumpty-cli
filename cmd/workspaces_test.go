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
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestWSCommands_workWithoutDefaultWorkspace(t *testing.T) {
	t.Run("invite", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := mocks.NewMockClientAPI(ctrl)
		mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
			{UID: "ws-1", Name: "Production", Slug: "prod-team"},
		}, nil)
		mock.EXPECT().InviteWorkspaceMember(gomock.Any(), "ws-1", "prod-team", api.InviteWorkspaceMemberRequest{
			Email: "ada@example.com",
			Role:  "developer",
		}).Return(api.WorkspaceInvitation{Email: "ada@example.com", Role: "developer", ExpiresAt: "2026-11-25T10:00:00Z"}, nil)

		cmd := newWorkspacesCmd(newWSTestRuntime(t, mock))
		cmd.SetArgs([]string{"invite", "prod-team", "ada@example.com"})
		require.NoError(t, cmd.Execute())
	})

	t.Run("remove", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := mocks.NewMockClientAPI(ctrl)
		mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
			{UID: "ws-1", Name: "Production", Slug: "prod-team"},
		}, nil)
		mock.EXPECT().ListWorkspaceMembers(gomock.Any(), "ws-1", "prod-team").Return([]api.WorkspaceMember{
			{UID: "m-1", Username: "ada", Email: "ada@example.com"},
		}, nil)
		mock.EXPECT().RemoveWorkspaceMember(gomock.Any(), "ws-1", "prod-team", "m-1").Return(api.WorkspaceMember{}, nil)

		cmd := newWorkspacesCmd(newWSTestRuntime(t, mock))
		cmd.SetArgs([]string{"remove", "prod-team", "ada@example.com", "--yes"})
		require.NoError(t, cmd.Execute())
	})

	t.Run("role", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := mocks.NewMockClientAPI(ctrl)
		mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
			{UID: "ws-1", Name: "Production", Slug: "prod-team"},
		}, nil)
		mock.EXPECT().ListWorkspaceMembers(gomock.Any(), "ws-1", "prod-team").Return([]api.WorkspaceMember{
			{UID: "m-1", Username: "ada", Email: "ada@example.com"},
		}, nil)
		mock.EXPECT().UpdateWorkspaceMemberRole(gomock.Any(), "ws-1", "prod-team", "m-1", "viewer").Return(api.WorkspaceMember{}, nil)

		cmd := newWorkspacesCmd(newWSTestRuntime(t, mock))
		cmd.SetArgs([]string{"role", "prod-team", "ada@example.com", "viewer"})
		require.NoError(t, cmd.Execute())
	})
}

func TestWSMembers_listsWithoutDefaultWorkspace(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"table", []string{"members", "prod-team"}, "USERNAME"},
		{"json", []string{"members", "prod-team", "-o", "json"}, `"username": "ada"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
				{UID: "ws-1", Name: "Production", Slug: "prod-team"},
			}, nil)
			mock.EXPECT().ListWorkspaceMembers(gomock.Any(), "ws-1", "prod-team").Return([]api.WorkspaceMember{
				{UID: "m-1", Username: "ada", Email: "ada@example.com", Role: "owner"},
			}, nil)
			rt := newWSTestRuntime(t, mock)
			var out bytes.Buffer
			rt.Streams.Out = &out

			cmd := newWorkspacesCmd(rt)
			cmd.SetArgs(tt.args)

			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), tt.want)
		})
	}
}

func TestWSMembers_usageErrorsDoNotCallTheAPI(t *testing.T) {
	tests := []struct {
		name, token string
		args        []string
		wantErr     string
	}{
		{"no workspace", "tok", []string{"members"}, "missing workspace name"},
		{"too many arguments", "tok", []string{"members", "prod-team", "extra"}, `unexpected argument "extra"`},
		{"bad output format", "tok", []string{"members", "prod-team", "-o", "yaml"}, "yaml"},
		{"not logged in", "", []string{"members", "prod-team"}, "login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A mock with no expectations fails the test on any API call.
			rt := newWSTestRuntime(t, mocks.NewMockClientAPI(gomock.NewController(t)))
			rt.Config.Token = tt.token

			cmd := newWorkspacesCmd(rt)
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)

			require.ErrorContains(t, cmd.Execute(), tt.wantErr)
		})
	}
}

func newWSTestRuntime(t *testing.T, mock *mocks.MockClientAPI) *app.Runtime {
	t.Helper()
	return &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: &bytes.Buffer{}, ErrOut: io.Discard},
		APIClient: mock,
	}
}

func TestWSUse_args(t *testing.T) {
	_, err := runCLI(t, "ws", "use")
	require.ErrorContains(t, err, "missing workspace slug")

	_, err = runCLI(t, "ws", "use", "--clear", "acme")
	require.ErrorContains(t, err, "unknown command")

	_, err = runCLI(t, "ws", "use", "acme")
	require.ErrorContains(t, err, "missing rumpty login")

	out, err := runCLI(t, "workspace", "use", "--clear")
	require.NoError(t, err)
	assert.Contains(t, out, "Default workspace cleared.")
}

func TestHintSavedWorkspace(t *testing.T) {
	notFound := &api.Error{StatusCode: 404, Message: "workspace not found or access denied"}
	tests := []struct {
		name     string
		source   string
		err      error
		wantHint bool
	}{
		{name: "saved default", source: config.WorkspaceFromSaved, err: notFound, wantHint: true},
		{name: "flag", source: config.WorkspaceFromFlag, err: notFound},
		{name: "unrelated 404", source: config.WorkspaceFromSaved, err: &api.Error{StatusCode: 404, Message: "vm not found"}},
		{name: "server error", source: config.WorkspaceFromSaved, err: &api.Error{StatusCode: 500, Message: "workspace exploded"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateCreds(t)
			t.Setenv(credentials.EnvNoKeychain, "1")
			require.NoError(t, credentials.Save(credentials.File{Token: "tok", Username: "ada"}))
			cfg := &config.Config{}
			switch tt.source {
			case config.WorkspaceFromFlag:
				cfg.Workspace = "acme"
			case config.WorkspaceFromSaved:
				login := &config.Config{}
				login.Resolve()
				require.NoError(t, login.SaveDefaultWorkspace("acme"))
			}
			cfg.Resolve()
			require.Equal(t, tt.source, cfg.WorkspaceSource())

			_, hint := api.UserMessage(hintSavedWorkspace(cfg, tt.err))
			if tt.wantHint {
				assert.Equal(t, "acme is your default workspace; pick another with rumpty workspaces use <slug>", hint)
			} else {
				assert.Empty(t, hint)
			}
		})
	}
}

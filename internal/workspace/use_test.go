package workspace_test

import (
	"bytes"
	"context"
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
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/workspace"
)

func newUseRuntime(t *testing.T, mock *mocks.MockClientAPI, cfg *config.Config) (*app.Runtime, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    cfg,
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func loggedIn(t *testing.T) *config.Config {
	t.Helper()
	isolate(t)
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "tok", Username: "ada"}))
	cfg := &config.Config{}
	cfg.Resolve()
	return cfg
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	t.Setenv(config.EnvAPIURL, "")
	t.Setenv(config.EnvToken, "")
	t.Setenv(config.EnvWorkspace, "")
}

func TestUse_savesKnownWorkspace(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{{Slug: "personal"}, {Slug: "acme"}}, nil)
	rt, out := newUseRuntime(t, mock, loggedIn(t))

	require.NoError(t, workspace.Use(context.Background(), rt, " acme "))
	assert.Equal(t, "Default workspace: acme\n", out.String())
	assert.Equal(t, credentials.DefaultWorkspace{APIURL: "https://api.example", Username: "ada", Workspace: "acme"}, credentials.LoadWorkspace())
}

func TestUse_apiKeyFromEnvRefused(t *testing.T) {
	isolate(t)
	require.NoError(t, credentials.Save(credentials.File{Token: "ada-tok", Username: "ada"}))
	t.Setenv(config.EnvToken, "ci-key")
	cfg := &config.Config{}
	cfg.Resolve()
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{{Slug: "acme"}}, nil)
	rt, out := newUseRuntime(t, mock, cfg)

	err := workspace.Use(context.Background(), rt, "acme")
	require.ErrorContains(t, err, "set $RUMPTY_WORKSPACE instead")
	assert.True(t, config.IsUsageError(err))
	assert.Empty(t, out.String())
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
}

func TestUse_unknownWorkspaceListsYours(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{{Slug: "personal"}, {Slug: "acme"}}, nil)
	rt, out := newUseRuntime(t, mock, loggedIn(t))

	err := workspace.Use(context.Background(), rt, "nope")
	require.EqualError(t, err, `workspace "nope" not found; your workspaces: personal, acme`)
	assert.Empty(t, out.String())
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
}

func TestUse_noWorkspaces(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return(nil, nil)
	rt, _ := newUseRuntime(t, mock, loggedIn(t))

	require.ErrorContains(t, workspace.Use(context.Background(), rt, "acme"), "not a member of any workspace")
}

func TestUse_apiErrorSavesNothing(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return(nil, errors.New("boom"))
	rt, _ := newUseRuntime(t, mock, loggedIn(t))

	require.EqualError(t, workspace.Use(context.Background(), rt, "acme"), "boom")
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
}

func TestClearDefault(t *testing.T) {
	isolate(t)
	rt, out := newUseRuntime(t, nil, &config.Config{})
	require.NoError(t, credentials.SaveWorkspace(credentials.DefaultWorkspace{APIURL: "https://api.example", Workspace: "acme"}))

	require.NoError(t, workspace.ClearDefault(rt))
	assert.Equal(t, "Default workspace cleared.\n", out.String())
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
}

func TestCurrent(t *testing.T) {
	isolate(t)

	cfg := &config.Config{}
	cfg.Resolve()
	rt, _ := newUseRuntime(t, nil, cfg)
	err := workspace.Current(rt)
	require.ErrorContains(t, err, "no workspace set; run rumpty workspaces use <slug>")
	assert.True(t, config.IsUsageError(err))

	t.Setenv(config.EnvWorkspace, "acme")
	cfg = &config.Config{}
	cfg.Resolve()
	rt, out := newUseRuntime(t, nil, cfg)
	require.NoError(t, workspace.Current(rt))
	assert.Equal(t, "acme (from $RUMPTY_WORKSPACE)\n", out.String())
}

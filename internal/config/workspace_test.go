package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func isolateWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv(credentials.EnvNoKeychain, "1")
	t.Setenv(config.EnvAPIURL, "")
	t.Setenv(config.EnvToken, "")
	t.Setenv(config.EnvWorkspace, "")
	return dir
}

func saveLogin(t *testing.T, apiURL, username string) {
	t.Helper()
	require.NoError(t, credentials.Save(credentials.File{APIURL: apiURL, Token: "tok", Username: username}))
}

func TestResolve_workspaceOrder(t *testing.T) {
	tests := []struct {
		name       string
		flag, env  string
		want, from string
	}{
		{name: "flag beats env and saved", flag: "from-flag", env: "from-env", want: "from-flag", from: config.WorkspaceFromFlag},
		{name: "env beats saved", env: "from-env", want: "from-env", from: config.WorkspaceFromEnv},
		{name: "saved when nothing else", want: "from-saved", from: config.WorkspaceFromSaved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateWorkspace(t)
			saveLogin(t, "https://api.example", "ada")
			require.NoError(t, credentials.SaveWorkspace(credentials.DefaultWorkspace{
				APIURL: "https://api.example", Username: "ada", Workspace: "from-saved",
			}))
			t.Setenv(config.EnvWorkspace, tt.env)

			cfg := config.Config{Workspace: tt.flag}
			cfg.Resolve()
			assert.Equal(t, tt.want, cfg.Workspace)
			assert.Equal(t, tt.from, cfg.WorkspaceSource())
			require.NoError(t, cfg.ValidateForSSH())
		})
	}
}

func TestResolve_secondCallKeepsSource(t *testing.T) {
	isolateWorkspace(t)
	t.Setenv(config.EnvWorkspace, "from-env")
	cfg := config.Config{}
	cfg.Resolve()
	cfg.Resolve()
	assert.Equal(t, config.WorkspaceFromEnv, cfg.WorkspaceSource())
}

func TestResolve_savedWorkspaceScopedToAPIURLAndLogin(t *testing.T) {
	tests := []struct {
		name     string
		apiURL   string
		username string
		want     string
	}{
		{name: "same API URL and login", apiURL: "https://API.example/", username: "ada", want: "acme"},
		{name: "other API URL", apiURL: "https://staging.example", username: "ada"},
		{name: "other login", apiURL: "https://api.example", username: "bob"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateWorkspace(t)
			saveLogin(t, "https://api.example", "ada")
			cfg := config.Config{}
			cfg.Resolve()
			require.NoError(t, cfg.SaveDefaultWorkspace("acme"))

			saveLogin(t, "https://api.example", tt.username)
			cfg = config.Config{APIURL: tt.apiURL}
			cfg.Resolve()
			assert.Equal(t, tt.want, cfg.Workspace)
			if tt.want == "" {
				assert.Empty(t, cfg.WorkspaceSource())
				require.ErrorContains(t, cfg.ValidateForSSH(), "rumpty workspaces use <slug>")
			}
		})
	}
}

func TestResolve_corruptWorkspaceFileIgnored(t *testing.T) {
	dir := isolateWorkspace(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "rumpty"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rumpty", "workspace.json"), []byte("{not json"), 0o600))

	cfg := config.Config{}
	cfg.Resolve()
	assert.Empty(t, cfg.Workspace)
	assert.Empty(t, cfg.WorkspaceSource())
}

func TestResolve_savedWorkspaceNeedsSavedLoginToken(t *testing.T) {
	isolateWorkspace(t)
	saveLogin(t, "https://api.example", "ada")
	cfg := config.Config{}
	cfg.Resolve()
	require.NoError(t, cfg.SaveDefaultWorkspace("ada-prod"))

	t.Setenv(config.EnvToken, "bobs-ci-key")
	cfg = config.Config{}
	cfg.Resolve()
	assert.Empty(t, cfg.Workspace)
	assert.Empty(t, cfg.WorkspaceSource())

	cfg = config.Config{Token: "flag-key"}
	cfg.Resolve()
	assert.Empty(t, cfg.Workspace)
	err := cfg.SaveDefaultWorkspace("ada-prod")
	require.ErrorContains(t, err, "needs rumpty login")
	assert.True(t, config.IsUsageError(err))
}

func TestResolve_noLoginNeverSavesOrUsesDefault(t *testing.T) {
	isolateWorkspace(t)
	require.NoError(t, credentials.SaveWorkspace(credentials.DefaultWorkspace{APIURL: config.DefaultAPIURL, Workspace: "alice-ws"}))
	t.Setenv(config.EnvToken, "any-key")
	cfg := config.Config{}
	cfg.Resolve()
	assert.Empty(t, cfg.Workspace)
	require.Error(t, cfg.SaveDefaultWorkspace("x"))
}

func TestResolve_secondCallRechecksAPIURL(t *testing.T) {
	isolateWorkspace(t)
	saveLogin(t, "https://api.example", "ada")
	cfg := config.Config{}
	cfg.Resolve()
	require.NoError(t, cfg.SaveDefaultWorkspace("prod-ws"))

	cfg = config.Config{}
	cfg.Resolve()
	require.Equal(t, "prod-ws", cfg.Workspace)

	cfg.APIURL = "https://staging.example"
	cfg.Resolve()
	assert.Empty(t, cfg.Workspace)
	assert.Empty(t, cfg.WorkspaceSource())

	cfg.APIURL = "https://api.example"
	cfg.Resolve()
	cfg.Workspace = "typed-later"
	cfg.Resolve()
	assert.Equal(t, "typed-later", cfg.Workspace)
	assert.Equal(t, config.WorkspaceFromFlag, cfg.WorkspaceSource())
}

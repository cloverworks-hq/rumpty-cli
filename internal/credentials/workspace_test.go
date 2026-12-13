package credentials_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func TestSaveWorkspace_createsPrivateFileInMissingDir(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not", "there")
	t.Setenv("XDG_CONFIG_HOME", root)

	want := credentials.DefaultWorkspace{APIURL: "https://api.example", Username: "ada", Workspace: "acme"}
	require.NoError(t, credentials.SaveWorkspace(want))
	assert.Equal(t, want, credentials.LoadWorkspace())

	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(filepath.Join(root, "rumpty", "workspace.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestLoadWorkspace_missingOrCorrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "rumpty"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rumpty", "workspace.json"), []byte("\x00garbage"), 0o600))
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
}

func TestClear_removesDefaultWorkspace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	require.NoError(t, credentials.SaveWorkspace(credentials.DefaultWorkspace{APIURL: "https://api.example", Workspace: "acme"}))

	require.NoError(t, credentials.Clear())
	assert.Equal(t, credentials.DefaultWorkspace{}, credentials.LoadWorkspace())
	require.NoError(t, credentials.ClearWorkspace())
}

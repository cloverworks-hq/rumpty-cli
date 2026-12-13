package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
)

var liveRuns = []api.DeploymentRun{
	{UID: "01a50000-eeee-7000", Status: "building", SourceUID: "src-10"},
	{UID: "01a40000-ffff-7000", Status: "failed", SourceUID: "src-9"},
	{UID: "01a30000-aaaa-7000", Status: "ready", SourceUID: "src-1", CommitSHA: "abc123", CreatedAt: "2026-12-10T14:03:00Z"},
}

func liveArchive(t *testing.T, files map[string]string) (*api.SourceDownload, []byte) {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	listing, err := source.Scan(dir)
	require.NoError(t, err)
	archive, err := source.Pack(t.Context(), listing)
	require.NoError(t, err)
	t.Cleanup(archive.Remove)
	data, err := os.ReadFile(archive.Path)
	require.NoError(t, err)
	return &api.SourceDownload{URL: "https://storage.example/get", SizeBytes: archive.Size, SHA256: archive.SHA256, Format: "tar.gz"}, data
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		require.NoError(t, os.WriteFile(dir+"/"+name, []byte(body), 0o600))
	}
}

func expectLiveSource(m *mocks.MockClientAPIMockRecorder, deployment *api.Deployment, download *api.SourceDownload, data []byte) {
	gomock.InOrder(
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
		m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(*deployment, nil),
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(liveRuns, nil),
		m.GetDeploymentSourceDownload(gomock.Any(), "acme", "src-1").Return(*download, nil),
		m.DownloadDeploymentSource(gomock.Any(), download).Return(io.NopCloser(bytes.NewReader(data)), nil),
	)
}

func changedFolder(t *testing.T) (string, func(*mocks.MockClientAPIMockRecorder)) {
	t.Helper()
	download, data := liveArchive(t, map[string]string{"index.js": "one\ntwo\n", "old.txt": "bye\n", "same.txt": "same\n"})
	dir := appFolder(t, map[string]string{"index.js": "one\n2\n", "new.txt": "hi\n", "same.txt": "same\n", ".gitignore": "debug.log\n", "debug.log": "noise\n"})
	linkFolder(t, dir)
	return dir, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &folderApp, download, data) }
}

func TestDeployDiff_showsStatAndUnifiedDiffs(t *testing.T) {
	dir, setup := changedFolder(t)
	out, _, err := runDeployFolder(t, setup, "diff", dir)
	require.NoError(t, err)
	assert.Contains(t, out, dir+" vs my-app live run 01a30000-aaaa")
	assert.Regexp(t, `A  \.gitignore\s+\+1 -0`, out)
	assert.Regexp(t, `M  index\.js\s+\+1 -1`, out)
	assert.Regexp(t, `A  new\.txt\s+\+1 -0`, out)
	assert.Regexp(t, `D  old\.txt\s+\+0 -1`, out)
	assert.Contains(t, out, "4 files changed, +3 -2\n")
	assert.Contains(t, out, "--- a/index.js\n+++ b/index.js\n@@ -1,2 +1,2 @@\n one\n-two\n+2\n")
	assert.NotContains(t, out, "same.txt")
	assert.NotContains(t, out, "noise")
}

func TestDeployDiff_noPagerWithoutATerminal(t *testing.T) {
	t.Setenv("RUMPTY_PAGER", "false")
	dir, setup := changedFolder(t)
	out, _, err := runDeployFolder(t, setup, "diff", dir, "--name-only")
	require.NoError(t, err)
	assert.Equal(t, ".gitignore\nindex.js\nnew.txt\nold.txt\n", out)
}

func TestDeployDiff_statNameOnlyAndJSON(t *testing.T) {
	dir, setup := changedFolder(t)
	out, _, err := runDeployFolder(t, setup, "diff", dir, "--stat")
	require.NoError(t, err)
	assert.Contains(t, out, "4 files changed")
	assert.Regexp(t, `M  index\.js\s+\+1 -1`, out)
	assert.NotContains(t, out, "@@")

	dir, setup = changedFolder(t)
	out, _, err = runDeployFolder(t, setup, "diff", dir, "--name-only")
	require.NoError(t, err)
	assert.Equal(t, ".gitignore\nindex.js\nnew.txt\nold.txt\n", out)

	dir, setup = changedFolder(t)
	out, _, err = runDeployFolder(t, setup, "diff", dir, "--json")
	require.NoError(t, err)
	var got struct {
		Deployment string           `json:"deployment"`
		LiveRun    string           `json:"live_run"`
		Files      []map[string]any `json:"files"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "my-app", got.Deployment)
	assert.Equal(t, "01a30000-aaaa-7000", got.LiveRun)
	require.Len(t, got.Files, 4)
	assert.Equal(t, map[string]any{"path": "index.js", "status": "modified", "old_size_bytes": float64(8), "new_size_bytes": float64(6), "added_lines": float64(1), "deleted_lines": float64(1)}, got.Files[1])
	assert.NotContains(t, out, "two")
}

func TestDeployDiff_exitCode(t *testing.T) {
	dir, setup := changedFolder(t)
	_, _, err := runDeployFolder(t, setup, "diff", dir, "--exit-code", "--stat")
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 1, exit.Code)

	dir, setup = changedFolder(t)
	_, _, err = runDeployFolder(t, setup, "diff", dir, "--stat")
	require.NoError(t, err)

	files := map[string]string{"index.js": "x\n"}
	download, data := liveArchive(t, files)
	dir = appFolder(t, files)
	linkFolder(t, dir)
	out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &folderApp, download, data) }, "diff", dir, "--exit-code")
	require.NoError(t, err)
	assert.Contains(t, out, "No changes since the live run.")
}

func TestDeployDiff_settingsSection(t *testing.T) {
	files := map[string]string{"index.js": "x\n", "rumpty.toml": "[run]\nport = 3000\ncommand = \"node server.js\"\n\n[env]\nA = \"1\"\n"}
	download, data := liveArchive(t, files)
	dir := appFolder(t, files)
	linkFolder(t, dir)
	app := folderApp
	app.Port, app.StartCommand = 8080, "node server.js"
	out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &app, download, data) }, "diff", dir, "--exit-code")
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Contains(t, out, "rumpty.toml would change:\n  port: 8080 → 3000\n")
	assert.NotContains(t, out, "start command")
	assert.Contains(t, out, "rumpty.toml also sets 1 env var; their values are not compared.")
	assert.NotContains(t, out, "No changes")
}

func TestDeployDiff_buildMethod(t *testing.T) {
	tests := []struct {
		name, file, method, want string
		dockerfile               *string
	}{
		{name: "railpack matches auto", method: "railpack", dockerfile: ptr("Dockerfile"), want: "No changes"},
		{name: "dockerfile differs from auto", method: "dockerfile", dockerfile: ptr("Dockerfile"), want: "rumpty.toml would change:\n  build method: \"dockerfile\" → \"auto\"\n"},
		{name: "older server is not compared", method: "dockerfile", want: "No changes"},
		{name: "dockerfile path is compared clean", file: "[build]\nmethod = \"dockerfile\"\ndockerfile = \"docker/Dockerfile\"\n", method: "dockerfile", dockerfile: ptr("./docker/Dockerfile"), want: "No changes"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.file == "" {
				tc.file = "[build]\nmethod = \"auto\"\n"
			}
			files := map[string]string{"index.js": "x\n", "rumpty.toml": tc.file}
			download, data := liveArchive(t, files)
			dir := appFolder(t, files)
			linkFolder(t, dir)
			app := folderApp
			app.BuildMethod, app.DockerfilePath = tc.method, tc.dockerfile
			out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &app, download, data) }, "diff", dir)
			require.NoError(t, err)
			assert.Contains(t, out, tc.want)
		})
	}
}

func TestDeployDiff_badChecksumIsAnError(t *testing.T) {
	download, data := liveArchive(t, map[string]string{"index.js": "x\n"})
	download.SHA256 = "00"
	dir := appFolder(t, map[string]string{"index.js": "x\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &folderApp, download, data) }, "diff", dir)
	require.ErrorContains(t, err, "does not match its checksum")
}

func TestDeployDiff_gitDeploymentPrintsACompareLink(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x\n"})
	linkFolder(t, dir)
	app := folderApp
	app.RepoURL, app.Branch = "https://github.com/acme/shop.git", "main"
	out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(app, nil),
			m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(liveRuns, nil),
		)
	}, "diff", dir)
	require.NoError(t, err)
	assert.Contains(t, out, "my-app builds from git (branch main); the live run 01a30000-aaaa is commit abc123.")
	assert.Contains(t, out, "Compare: https://github.com/acme/shop/compare/abc123...main")
}

func TestDeployDiff_notLinkedOrNeverDeployedExitsZero(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x\n"})
	out, errOut, err := runDeployFolder(t, nil, "diff", dir, "--exit-code")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "This folder is not linked to a deployment")

	linkFolder(t, dir)
	out, errOut, err = runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "r", Status: "failed"}}, nil),
		)
	}, "diff", dir, "--exit-code")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "my-app has no live run yet")
}

func TestDeployDiff_secretsStopItLikeADeploy(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x\n", ".env": "TOKEN=1\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(liveRuns, nil),
		)
	}, "diff", dir)
	var secrets *source.SecretsError
	require.ErrorAs(t, err, &secrets)
}

func TestDeployDiff_failuresExit2WithExitCode(t *testing.T) {
	download, data := liveArchive(t, map[string]string{"index.js": "x\n"})
	download.SHA256 = "00"
	dir := appFolder(t, map[string]string{"index.js": "y\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &folderApp, download, data) }, "diff", dir, "--exit-code")
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 2, exit.Code)
	require.ErrorContains(t, err, "does not match its checksum")
}

func TestDeployDiff_olderServer(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x\n"})
	linkFolder(t, dir)
	listRuns := func(m *mocks.MockClientAPIMockRecorder, runs []api.DeploymentRun) {
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil)
		m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(runs, nil)
	}

	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		listRuns(m, liveRuns)
		m.GetDeploymentSourceDownload(gomock.Any(), "acme", "src-1").Return(api.SourceDownload{}, &api.Error{StatusCode: 404, Message: "not found"})
	}, "diff", dir)
	require.ErrorContains(t, err, "the live source can't be downloaded")

	_, _, err = runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		listRuns(m, liveRuns)
		m.GetDeploymentSourceDownload(gomock.Any(), "acme", "src-1").Return(api.SourceDownload{URL: "https://storage.example/get", Format: "tar.gz"}, nil)
	}, "diff", dir)
	require.ErrorContains(t, err, "did not say the size and checksum")

	out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		listRuns(m, []api.DeploymentRun{{UID: "01a30000-aaaa-7000", Status: "ready", CommitSHA: "abc123"}})
	}, "diff", dir)
	require.NoError(t, err)
	assert.Contains(t, out, "my-app builds from git; the live run 01a30000-aaaa is commit abc123.")
}

func TestDeployDiff_settingsJSONAndRootNormalised(t *testing.T) {
	files := map[string]string{"index.js": "x\n", "rumpty.toml": "root = \"apps/api\"\n\n[health]\npath = \"/healthz\"\n"}
	download, data := liveArchive(t, files)
	dir := appFolder(t, files)
	linkFolder(t, dir)
	app := folderApp
	app.RootDirectory = "/apps/api/"
	out, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) { expectLiveSource(m, &app, download, data) }, "diff", dir, "--json")
	require.NoError(t, err)
	var got struct {
		Files    []any `json:"files"`
		Settings []struct {
			Field string          `json:"field"`
			Label string          `json:"label"`
			Old   json.RawMessage `json:"old"`
			New   json.RawMessage `json:"new"`
		} `json:"settings"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Empty(t, got.Files)
	require.Len(t, got.Settings, 1)
	assert.Equal(t, "health_check_path", got.Settings[0].Field)
	assert.Equal(t, "health path", got.Settings[0].Label)
	assert.JSONEq(t, `""`, string(got.Settings[0].Old))
	assert.JSONEq(t, `"/healthz"`, string(got.Settings[0].New))
}

func TestDeployDiff_aFolderNamedDiffIsDeployedWithDotSlash(t *testing.T) {
	parent := appFolder(t, map[string]string{"diff/inside.txt": "x\n"})
	t.Chdir(parent)
	out, _, err := runDeployFolder(t, nil, "./diff", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "inside.txt")

	out, errOut, err := runDeployFolder(t, nil, "diff")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "This folder is not linked to a deployment")
}

func TestDeployDiff_statAndNameOnlyConflict(t *testing.T) {
	_, _, err := runDeployFolder(t, nil, "diff", "--stat", "--name-only")
	require.ErrorContains(t, err, "can't be combined")
}

func TestDeployDiff_noAccessToTheSourceStillShowsSettings(t *testing.T) {
	files := map[string]string{"index.js": "x\n", "rumpty.toml": "[run]\nport = 3000\n"}
	dir := appFolder(t, files)
	linkFolder(t, dir)
	setup := func(m *mocks.MockClientAPIMockRecorder) {
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil)
		m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(liveRuns, nil)
		m.GetDeploymentSourceDownload(gomock.Any(), "acme", "src-1").Return(api.SourceDownload{}, &api.Error{StatusCode: 403, Message: "forbidden"})
	}
	out, errOut, err := runDeployFolder(t, setup, "diff", dir)
	require.NoError(t, err)
	assert.Contains(t, errOut, "You don't have access to this deployment's source (it needs permission to read secrets), so files can't be compared.")
	assert.Contains(t, out, "rumpty.toml would change:\n  port: 0 → 3000\n")
	assert.NotContains(t, out, "No changes")

	_, _, err = runDeployFolder(t, setup, "diff", dir, "--exit-code")
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 2, exit.Code)
}

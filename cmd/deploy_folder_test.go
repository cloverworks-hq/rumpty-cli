package commands

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runDeployFolder(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out, errOut bytes.Buffer
	rt.Streams.Out, rt.Streams.ErrOut = &out, &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "deploy"}, args...))
	err := root.Execute()
	return out.String(), errOut.String(), err
}

func appFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "My App")
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
	return dir
}

func linkFolder(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".rumpty"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".rumpty", "project.json"), []byte(`{"version":1,"workspace":"ws-1","deployment":"dep-1"}`), 0o600))
}

var (
	folderWorkspaces = []api.Workspace{{UID: "ws-1", Slug: "acme", IsDefault: true}}
	folderPlans      = []api.DeploymentPlan{
		{Slug: "deploy-tiny", Name: "Tiny", MonthlyPriceCents: 500, Currency: "USD", Available: true},
		{Slug: "deploy-free", Name: "Free", FreeAllowanceCount: 1, Currency: "USD", Available: true},
	}
	folderUpload = &api.SourceUpload{URL: "https://storage.example/k", Method: "PUT", Headers: map[string]string{"x-amz-checksum-sha256": "c3Vt"}}
	folderApp    = api.Deployment{UID: "dep-1", Slug: "my-app", Name: "my-app", DefaultPublicURL: "https://my-app.example.app"}
)

func archiveNames(t *testing.T, body io.Reader) ([]string, string) {
	t.Helper()
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	gz, err := gzip.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names, hex.EncodeToString(sum[:])
		}
		require.NoError(t, err)
		names = append(names, hdr.Name)
	}
}

func TestDeployFolder_firstRunCreatesLinksAndFollows(t *testing.T) {
	dir := appFolder(t, map[string]string{"package.json": `{"scripts":{"start":"PORT=3000 node index.js"}}`, "index.js": "x", ".gitignore": "*.log\n", "debug.log": "", "node_modules/a/b.js": ""})
	var sent string
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.ListDeploymentPlans(gomock.Any()).Return(folderPlans, nil),
			m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).DoAndReturn(func(_ context.Context, _ string, req *api.CreateDeploymentSourceRequest) (api.DeploymentSourceRegistration, error) {
				assert.Empty(t, req.Deployment)
				assert.Len(t, req.SHA256, 64)
				sent = req.SHA256
				return api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-1", Status: "pending"}, Upload: folderUpload}, nil
			}),
			m.UploadDeploymentSource(gomock.Any(), folderUpload, gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, _ *api.SourceUpload, body io.Reader, size int64) error {
				names, sum := archiveNames(t, body)
				assert.Equal(t, []string{".gitignore", "index.js", "package.json"}, names)
				assert.Equal(t, sent, sum)
				assert.Positive(t, size)
				return nil
			}),
			m.CompleteDeploymentSource(gomock.Any(), "acme", "src-1").Return(api.DeploymentSource{UID: "src-1", Status: "ready"}, nil),
			m.CreateDeployment(gomock.Any(), "acme", &api.CreateDeploymentRequest{Name: "my-app", PlanSlug: "deploy-free", SourceUID: "src-1", Port: 3000, DeployNow: true}, gomock.Any()).
				Return(api.DeploymentOperation{Deployment: &folderApp, Run: &api.DeploymentRun{UID: "01a30000-aaaa-7000", Status: "ready"}}, nil),
			m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a30000-aaaa-7000").Return([]api.DeploymentLogLine{
				{UID: "l1", Step: "building", Stream: "stdout", Message: "$ buildctl build --local context=/workspace/run/source"},
				{UID: "l2", Step: "complete", Stream: "progress", Message: "Build completed."},
			}, nil),
			m.GetDeploymentRun(gomock.Any(), "acme", "dep-1", "01a30000-aaaa-7000").Return(api.DeploymentRun{UID: "01a30000-aaaa-7000", Status: "ready"}, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(api.Deployment{UID: "dep-1", PublicURL: "https://my-app.example.app"}, nil),
		)
	}, dir, "--plan", "deploy-free")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.NotContains(t, errOut, "buildctl")
	assert.Contains(t, errOut, "Deploying my-app to acme\n")
	assert.Regexp(t, `✓ Preparing source +3 files · \d+ B `, errOut)
	assert.Regexp(t, `✓ Uploading source +\d+ B `, errOut)
	assert.Regexp(t, `✓ Creating app +deploy-free `, errOut)
	assert.Contains(t, errOut, "Linked this folder to my-app in .rumpty/project.json")
	assert.Regexp(t, `✓ Starting deploy +run 01a30000-aaaa `, errOut)
	assert.Regexp(t, `› Building application +Build completed\n`, errOut)
	assert.Regexp(t, `✓ Building application +[\d.]+s\n`, errOut)
	assert.Contains(t, errOut, "✓ Deployment successful in ")
	assert.Contains(t, errOut, "  Live at https://my-app.example.app\n")

	data, err := os.ReadFile(filepath.Join(dir, ".rumpty", "project.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":1,"workspace":"ws-1","deployment":"dep-1"}`, string(data))
}

func TestDeployFolder_linkedFolderReusesTheUploadAndDetaches(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).DoAndReturn(func(_ context.Context, _ string, req *api.CreateDeploymentSourceRequest) (api.DeploymentSourceRegistration, error) {
				assert.Equal(t, "dep-1", req.Deployment)
				return api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-9", Status: "ready"}}, nil
			}),
			m.DeploySource(gomock.Any(), "acme", "dep-1", api.DeploySourceRequest{SourceUID: "src-9", CommitMessage: "hotfix"}, gomock.Any()).
				Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a30000-bbbb-7000", Status: "queued"}}, nil),
		)
	}, dir, "--detach", "--json", "--message", "hotfix")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "dep-1", got["deployment"])
	assert.Equal(t, "01a30000-bbbb-7000", got["run"])
	assert.Equal(t, "https://my-app.example.app", got["url"])
	src := got["source"].(map[string]any)
	assert.Equal(t, "src-9", src["uid"])
	assert.Equal(t, true, src["reused"])
	assert.Len(t, src["sha256"], 64)
	assert.Regexp(t, `✓ Uploading source +cache hit `, errOut)
	assert.Regexp(t, `✓ Starting deploy +run 01a30000-bbbb `, errOut)
	assert.Contains(t, errOut, "Watch it with: rumpty deploy logs my-app -f\n")
	assert.NotContains(t, errOut, "Linked this folder")
}

func TestDeployFolder_logsStreamsTheFullBuildLog(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).Return(api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-1", Status: "ready"}}, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a30000-dddd-7000"}}, nil),
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{folderApp}, nil),
			m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "01a30000-dddd-7000", Status: "ready"}}, nil),
			m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a30000-dddd-7000").Return([]api.DeploymentLogLine{
				{UID: "l1", Stream: "stdout", Message: "$ buildctl build --local context=/workspace/run/source"},
				{UID: "l2", Stream: "progress", Message: "Build completed."},
			}, nil),
			m.GetDeploymentRun(gomock.Any(), "acme", "dep-1", "01a30000-dddd-7000").Return(api.DeploymentRun{UID: "01a30000-dddd-7000", Status: "ready"}, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
		)
	}, dir, "--logs")
	require.NoError(t, err)
	assert.Equal(t, "$ buildctl build --local context=/workspace/run/source\nBuild completed.\n", out)
	assert.NotContains(t, errOut, "is ready in")
	assert.Contains(t, errOut, "Live at https://my-app.example.app")
}

func TestDeployFolder_logsCantBeCombinedWithDetach(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	_, _, err := runDeployFolder(t, nil, dir, "--logs", "--detach")
	require.ErrorContains(t, err, "--logs and --detach can't be combined")
	assert.True(t, config.IsUsageError(err))
}

func TestDeployFolder_noTerminalWithoutPlanFailsBeforeUploading(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil)
		m.ListDeploymentPlans(gomock.Any()).Return(folderPlans, nil)
	}, dir)
	require.ErrorContains(t, err, "choose a plan with --plan")
	assert.Contains(t, err.Error(), "deploy-free")
	assert.NoFileExists(t, filepath.Join(dir, ".rumpty", "project.json"))
}

func TestDeployFolder_linkedDeploymentIsGone(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil)
		m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(api.Deployment{}, &api.Error{StatusCode: 404, Message: "deployment not found"})
	}, dir)
	require.ErrorContains(t, err, "linked (.rumpty/project.json) to a deployment that no longer exists or that you can no longer access; delete .rumpty/project.json")
}

func TestDeployFolder_refusesSecretsBeforeCallingTheAPI(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", ".env": "TOKEN=1"})
	_, _, err := runDeployFolder(t, nil, dir)
	require.ErrorContains(t, err, "refusing to upload files that look like secrets:\n  .env")
}

func TestDeployFolder_dryRunUploadsNothing(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "hello", "dist/x.js": "", ".gitignore": "dist/\n"})
	out, errOut, err := runDeployFolder(t, nil, dir, "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "index.js")
	assert.NotContains(t, out, "dist/x.js")
	assert.Contains(t, errOut, "2 files, 11 B (ignore rules from .gitignore). Nothing was uploaded.")
}

func TestDeployFolder_subcommandsStillWork(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{folderApp}, nil)
	}, "ls")
	require.NoError(t, err)
	assert.Contains(t, out, "my-app")

	_, _, err = runDeploy(t, nil, "lgs")
	require.ErrorContains(t, err, `"lgs" is not a folder; did you mean rumpty deploy`)
	assert.True(t, config.IsUsageError(err))
}

func TestDeployFolder_refusesTheHomeFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(home)
	_, _, err := runDeployFolder(t, nil)
	require.ErrorContains(t, err, "refusing to deploy your whole home or root folder")
	assert.True(t, config.IsUsageError(err))
}

func TestDeployFolder_rejectsAnInvalidPortBeforeReading(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	_, errOut, err := runDeployFolder(t, nil, dir, "--port", "70000")
	require.ErrorContains(t, err, "--port must be between 1 and 65535")
	assert.True(t, config.IsUsageError(err))
	assert.NotContains(t, errOut, "Reading")
}

func TestDeployFolder_failedBuildShowsTheFailureAndNextSteps(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	failed := api.DeploymentRun{UID: "01a30000-eeee-7000", Status: "failed", LastFailure: "npm run build exited 1", CreatedAt: "2026-12-14T18:00:00Z", FinishedAt: "2026-12-14T18:01:30Z"}
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).Return(api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-1", Status: "ready"}}, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{Run: &failed}, nil),
			m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a30000-eeee-7000").Return([]api.DeploymentLogLine{
				{UID: "1", Step: "cloning", Stream: "progress", Message: "Preparing uploaded source.", OccurredAt: "2026-12-14T18:00:05Z"},
				{UID: "2", Step: "building", Stream: "progress", Message: "Building image.", OccurredAt: "2026-12-14T18:00:10Z"},
				{UID: "3", Step: "building", Stream: "stdout", Message: "#9 0.93 Error: missing config: API_URL", OccurredAt: "2026-12-14T18:01:20Z"},
			}, nil),
			m.GetDeploymentRun(gomock.Any(), "acme", "dep-1", "01a30000-eeee-7000").Return(failed, nil),
		)
	}, dir)
	require.EqualError(t, err, "run 01a30000-eeee failed: npm run build exited 1")
	assert.Empty(t, out)
	assert.Regexp(t, `✓ Starting deploy +run 01a30000-eeee +5\.0s\n`, errOut)
	assert.Regexp(t, `✗ Building application +Building image +1m 25s\n`, errOut)
	assert.Contains(t, errOut, "\n  ✗ Deployment failed\n")
	assert.Contains(t, errOut, "Error: missing config: API_URL\n")
	assert.Contains(t, errOut, "See the full log:               rumpty deploy logs my-app --run 01a30000-eeee --ws acme\n")
	assert.Contains(t, errOut, "Stream the full log next time:  run the same command with --logs\n")
	assert.NotContains(t, errOut, "Live at")
}

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

const fullToml = `[run]
command = "node server.js"
port = 3000

[health]
path = "/healthz"

[scale]
min_instances = 1
max_instances = 3
sleep_when_idle_minutes = 10

[env]
LOG_LEVEL = "info"
NODE_ENV = "production"
REGION = "eu"
`

func ptr[T any](v T) *T { return &v }

func expectUpload(m *mocks.MockClientAPIMockRecorder, deployment string) *gomock.Call {
	return m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).DoAndReturn(func(_ context.Context, _ string, req *api.CreateDeploymentSourceRequest) (api.DeploymentSourceRegistration, error) {
		if req.Deployment != deployment {
			return api.DeploymentSourceRegistration{}, &api.Error{StatusCode: 400, Message: "unexpected deployment " + req.Deployment}
		}
		return api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-1", Status: "ready"}}, nil
	})
}

func TestDeployToml_invalidFileStopsBeforeAnyAPICall(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[run]\nport = \"3000\"\n\n[build]\nmethd = \"auto\"\n"})
	linkFolder(t, dir)
	_, errOut, err := runDeployFolder(t, nil, dir, "--detach")
	require.Error(t, err)
	file := filepath.Join(dir, "rumpty.toml")
	assert.Contains(t, err.Error(), file+" is not valid; nothing was uploaded or changed")
	assert.Contains(t, err.Error(), file+":5: unknown key \"methd\" in [build]; did you mean \"method\"?")
	assert.Contains(t, err.Error(), file+":2: run.port must be an integer, not a string; remove the quotes")
	assert.NotContains(t, errOut, "Reading")
}

func TestDeployToml_invalidFileFailsTheDryRunToo(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[env]\nAPI_KEY = \"x\"\n"})
	_, _, err := runDeployFolder(t, nil, dir, "--dry-run")
	require.ErrorContains(t, err, "looks like a secret")
}

func TestDeployToml_linkedFolderSendsOnlyPresentFieldsAndSetsEnvWithoutDeleting(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": fullToml})
	linkFolder(t, dir)
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", &api.UpdateDeploymentRequest{
				StartCommand:           ptr("node server.js"),
				Port:                   ptr(3000),
				HealthCheckPath:        ptr("/healthz"),
				MinReplicas:            ptr(1),
				MaxReplicas:            ptr(3),
				ScaleToZeroEnabled:     ptr(true),
				ScaleToZeroIdleMinutes: ptr(10),
			}).Return(folderApp, nil),
			m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentEnvVar{
				{UID: "e-1", Key: "LOG_LEVEL", IsSecret: false},
				{UID: "e-2", Key: "NODE_ENV", IsSecret: false},
				{UID: "e-3", Key: "REGION", IsSecret: true},
				{UID: "e-4", Key: "OTHER", IsSecret: false},
			}, nil),
			m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e-1").Return(api.DeploymentEnvVar{Value: "debug"}, nil),
			m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "LOG_LEVEL", Value: "info", IsSecret: ptr(false)}).Return(api.DeploymentEnvVar{}, nil),
			m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e-2").Return(api.DeploymentEnvVar{Value: "production"}, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", api.DeploySourceRequest{SourceUID: "src-1"}, gomock.Any()).
				Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a30000-cccc-7000", Status: "queued"}}, nil),
		)
	}, dir, "--detach", "--json")
	require.NoError(t, err)
	assert.Regexp(t, `✓ Applying rumpty.toml +start command, port, health path, scale, 1 env var`, errOut)
	assert.Contains(t, errOut, "Warning: REGION is a secret on my-app; rumpty.toml leaves it as it is")
	var got struct {
		RumptyToml struct {
			Settings []string `json:"settings"`
			Env      []string `json:"env"`
		} `json:"rumpty_toml"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, []string{"start_command", "port", "health_check_path", "min_replicas", "max_replicas", "scale_to_zero_enabled", "scale_to_zero_idle_minutes"}, got.RumptyToml.Settings)
	assert.Equal(t, []string{"LOG_LEVEL"}, got.RumptyToml.Env)
}

func TestDeployToml_serverRefusalStopsBeforeDeploying(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[scale]\nmax_instances = 9\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", &api.UpdateDeploymentRequest{MaxReplicas: ptr(9)}).
				Return(api.Deployment{}, &api.Error{StatusCode: 400, Message: "max_replicas must be at most 1 on the Free plan"}),
		)
	}, dir, "--detach")
	require.Error(t, err)
	title, hint := api.UserMessage(err)
	assert.Equal(t, "rumpty.toml: max_replicas must be at most 1 on the Free plan", title)
	assert.Equal(t, "Sent: max_replicas. Nothing was deployed; fix rumpty.toml and deploy again.", hint)
}

func TestDeployToml_envFailureAfterSavedSettingsSaysWhatWasSaved(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[run]\nport = 3000\n\n[env]\nA = \"1\"\nB = \"2\"\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", &api.UpdateDeploymentRequest{Port: ptr(3000)}).Return(folderApp, nil),
			m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentEnvVar{{UID: "e-1", Key: "A"}}, nil),
			m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e-1").Return(api.DeploymentEnvVar{}, &api.Error{StatusCode: 403, Message: "forbidden"}),
			m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "A", Value: "1", IsSecret: ptr(false)}).Return(api.DeploymentEnvVar{}, nil),
			m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "B", Value: "2", IsSecret: ptr(false)}).
				Return(api.DeploymentEnvVar{}, &api.Error{StatusCode: 400, Message: "value is not allowed"}),
		)
	}, dir, "--detach")
	title, hint := api.UserMessage(err)
	assert.Equal(t, "rumpty.toml: value is not allowed", title)
	assert.Equal(t, "Sent: env.B. Already saved: port, A. Nothing was deployed; fix rumpty.toml and deploy again.", hint)
}

func TestDeployToml_serverErrorsAreNotBlamedOnTheFile(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[run]\nport = 3000\n"})
	linkFolder(t, dir)
	_, _, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.Deployment{}, &api.Error{StatusCode: 503, Message: "try again later"}),
		)
	}, dir, "--detach")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "applying rumpty.toml (port) failed. Nothing was deployed: try again later")
	assert.NotContains(t, err.Error(), "fix rumpty.toml")
}

func TestDeployToml_buildMethodIsSkippedWhenTheServerDoesNotReportIt(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[build]\nmethod = \"dockerfile\"\ndockerfile = \"docker/Dockerfile\"\ncommand = \"make\"\n"})
	linkFolder(t, dir)
	out, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(api.Deployment{UID: "dep-1", BuildMethod: "buildpack"}, nil),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", &api.UpdateDeploymentRequest{BuildCommand: ptr("make")}).Return(folderApp, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{}, nil),
		)
	}, dir, "--detach", "--json")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Warning: this server version ignores build.method and build.dockerfile in rumpty.toml")
	assert.Regexp(t, `✓ Applying rumpty.toml +build command `, errOut)
	assert.Contains(t, out, `"ignored": [`)
}

func TestDeployToml_buildMethodIsSentWhenTheServerReportsIt(t *testing.T) {
	tests := []struct {
		name, file, applied string
		want                *api.UpdateDeploymentRequest
	}{
		{
			name:    "dockerfile",
			file:    "[build]\nmethod = \"dockerfile\"\ndockerfile = \"docker/Dockerfile\"\n",
			applied: `✓ Applying rumpty.toml +build method, dockerfile `,
			want:    &api.UpdateDeploymentRequest{BuildMethod: ptr("dockerfile"), DockerfilePath: ptr("docker/Dockerfile")},
		},
		{
			name:    "auto",
			file:    "[build]\nmethod = \"auto\"\n",
			applied: `✓ Applying rumpty.toml +build method `,
			want:    &api.UpdateDeploymentRequest{BuildMethod: ptr("auto")},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": tc.file})
			linkFolder(t, dir)
			_, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
				gomock.InOrder(
					m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
					m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
					expectUpload(m, "dep-1"),
					m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(api.Deployment{UID: "dep-1", BuildMethod: "railpack", DockerfilePath: ptr("Dockerfile")}, nil),
					m.UpdateDeployment(gomock.Any(), "acme", "dep-1", tc.want).Return(folderApp, nil),
					m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{}, nil),
				)
			}, dir, "--detach")
			require.NoError(t, err)
			assert.NotContains(t, errOut, "Warning")
			assert.Regexp(t, tc.applied, errOut)
		})
	}
}

func TestDeployToml_dryRunListsTheBuildMethod(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[build]\nmethod = \"auto\"\n"})
	linkFolder(t, dir)
	_, errOut, err := runDeployFolder(t, nil, dir, "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Would apply rumpty.toml: build method. Nothing was changed.")
}

func TestDeployToml_newDeploymentTakesThePortFromTheFileAndAppliesBeforeTheFirstBuild(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[run]\nport = 4000\n\n[health]\npath = \"/up\"\n"})
	_, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.ListDeploymentPlans(gomock.Any()).Return(folderPlans, nil),
			expectUpload(m, ""),
			m.CreateDeployment(gomock.Any(), "acme", &api.CreateDeploymentRequest{Name: "my-app", PlanSlug: "deploy-free", SourceUID: "src-1", Port: 4000}, gomock.Any()).
				Return(api.DeploymentOperation{Deployment: &folderApp}, nil),
			m.UpdateDeployment(gomock.Any(), "acme", "dep-1", &api.UpdateDeploymentRequest{Port: ptr(4000), HealthCheckPath: ptr("/up")}).Return(folderApp, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", api.DeploySourceRequest{SourceUID: "src-1"}, gomock.Any()).
				Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a30000-dddd-7000"}}, nil),
		)
	}, dir, "--plan", "deploy-free", "--detach")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Linked this folder to my-app")
	assert.Regexp(t, `✓ Applying rumpty.toml +port, health path `, errOut)
	assert.Regexp(t, `✓ Starting deploy +run 01a30000-dddd `, errOut)
	assert.FileExists(t, filepath.Join(dir, ".rumpty", "project.json"))
}

func TestDeployToml_portFlagMustMatchTheFile(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "[run]\nport = 4000\n"})
	_, _, err := runDeployFolder(t, nil, dir, "--port", "5000")
	require.ErrorContains(t, err, "--port 5000 differs from port = 4000 in rumpty.toml")
	assert.True(t, config.IsUsageError(err))
}

func TestDeployToml_dryRunShowsTheChangesAndSendsNothing(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": fullToml})
	linkFolder(t, dir)
	_, errOut, err := runDeployFolder(t, nil, dir, "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Would apply rumpty.toml: start command, port, health path, scale, 3 env vars. Nothing was changed.")

	out, _, err := runDeployFolder(t, nil, dir, "--dry-run", "--json")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.NotEmpty(t, got["files"])
	assert.Equal(t, []any{"LOG_LEVEL", "NODE_ENV", "REGION"}, got["rumpty_toml"].(map[string]any)["env"])
}

func TestDeployToml_emptyFileChangesNothing(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x", "rumpty.toml": "# nothing yet\n"})
	linkFolder(t, dir)
	_, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			expectUpload(m, "dep-1"),
			m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{}, nil),
		)
	}, dir, "--detach")
	require.NoError(t, err)
	assert.NotContains(t, errOut, "rumpty.toml")
}

func runRoot(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, string, error) {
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
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), errOut.String(), err
}

func TestConfigValidate(t *testing.T) {
	dir := appFolder(t, map[string]string{"rumpty.toml": "[run]\nport = 3000\n[env]\nA = \"1\"\n"})
	_, errOut, err := runRoot(t, nil, "config", "validate", dir)
	require.NoError(t, err)
	assert.Contains(t, errOut, "is valid; it sets port, 1 env var")

	bad := filepath.Join(t.TempDir(), "custom.toml")
	require.NoError(t, os.WriteFile(bad, []byte("[run]\nport = 0\n"), 0o600))
	_, _, err = runRoot(t, nil, "config", "validate", bad)
	require.ErrorContains(t, err, bad+":2: run.port must be between 1 and 65535")
	assert.False(t, config.IsUsageError(err))

	_, _, err = runRoot(t, nil, "config", "validate", t.TempDir())
	require.ErrorContains(t, err, "has no rumpty.toml; create one with rumpty init")

	linked := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(dir, "rumpty.toml"), filepath.Join(linked, "rumpty.toml")))
	_, _, err = runRoot(t, nil, "config", "validate", linked)
	require.ErrorContains(t, err, "must be a regular file, not a symlink or directory")
}

func TestInit_writesAValidFileAndRefusesToOverwrite(t *testing.T) {
	dir := appFolder(t, map[string]string{"Dockerfile": "FROM node\nEXPOSE 3000\n"})
	_, errOut, err := runRoot(t, nil, "init", dir)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Wrote "+filepath.Join(dir, "rumpty.toml"))
	data, err := os.ReadFile(filepath.Join(dir, "rumpty.toml"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "# port = 3000")
	assert.Contains(t, string(data), "# Reference: https://github.com/cloverworks-hq/rumpty-cli/blob/master/docs/rumpty-toml.md\n")
	cfg, err := rumptytoml.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, &rumptytoml.Config{}, cfg)

	// The commented dockerfile example parses once uncommented next to method = "dockerfile".
	text := string(data)
	assert.Contains(t, text, "# Dockerfile path relative to root; only with method = \"dockerfile\".\n# dockerfile = \"Dockerfile\"\n")
	start := strings.Index(text, "# [build]\n")
	end := strings.Index(text, "# [run]\n")
	require.True(t, start >= 0 && end > start)
	// Uncomment only table and key lines, as a user would; prose comments start
	// with a capital letter and stay out.
	keyLine := regexp.MustCompile(`^# [a-z_]+ = `)
	var build strings.Builder
	for _, line := range strings.Split(text[start:end], "\n") {
		if strings.HasPrefix(line, "# [") || keyLine.MatchString(line) {
			build.WriteString(strings.TrimPrefix(line, "# ") + "\n")
		}
	}
	snippet := strings.Replace(build.String(), `method = "auto"`, `method = "dockerfile"`, 1)
	parsed, err := rumptytoml.Parse([]byte(snippet))
	require.NoError(t, err)
	assert.Equal(t, rumptytoml.Build{Method: ptr("dockerfile"), Command: ptr("npm run build"), Dockerfile: ptr("Dockerfile")}, parsed.Build)
	_, err = rumptytoml.Parse([]byte(build.String()))
	require.ErrorContains(t, err, `build.dockerfile is only allowed with method = "dockerfile"`)

	_, _, err = runRoot(t, nil, "init", dir)
	require.ErrorContains(t, err, "already exists; pass --force to replace it")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "rumpty.toml"), []byte("broken"), 0o600))
	_, _, err = runRoot(t, nil, "init", dir, "--force")
	require.NoError(t, err)
	_, err = rumptytoml.Load(dir)
	require.NoError(t, err)

	empty := t.TempDir()
	_, _, err = runRoot(t, nil, "init", empty)
	require.NoError(t, err)
	cfg, err = rumptytoml.Load(empty)
	require.NoError(t, err)
	assert.Nil(t, cfg.Run.Port)
}

var pulledApp = api.Deployment{
	UID: "dep-1", Slug: "my-app", RootDirectory: "apps/api", BuildMethod: "railpack", DockerfilePath: ptr("Dockerfile"), BuildCommand: "npm run build",
	StartCommand: "node \"dist/server.js\"", Port: 3000, HealthCheckPath: "/healthz",
	MinReplicas: 1, MaxReplicas: 4, TargetRequestRate: 50, ScaleToZeroEnabled: true, ScaleToZeroIdleMinutes: 15,
}

func TestConfigPull_linkedFolderRoundTrips(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	_, errOut, err := runRoot(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(pulledApp, nil),
		)
	}, "--token", "tok", "config", "pull", dir)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Wrote "+filepath.Join(dir, "rumpty.toml")+" from my-app")
	cfg, err := rumptytoml.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, &rumptytoml.Config{
		Root:   ptr("apps/api"),
		Build:  rumptytoml.Build{Command: ptr("npm run build")},
		Run:    rumptytoml.Run{Command: ptr("node \"dist/server.js\""), Port: ptr(3000)},
		Health: rumptytoml.Health{Path: ptr("/healthz")},
		Scale:  rumptytoml.Scale{MaxInstances: ptr(4), RequestsPerSecondPerInstance: ptr(50), SleepWhenIdleMinutes: ptr(15)},
	}, cfg)

	_, _, err = runRoot(t, nil, "--token", "tok", "config", "pull", dir)
	require.ErrorContains(t, err, "already exists; pass --force to replace it")
}

func TestConfigPull_stdoutWithPlainEnvOnly(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rumpty.toml"), []byte("keep"), 0o600))
	t.Chdir(dir)
	d := pulledApp
	d.BuildMethod, d.DockerfilePath, d.HealthCheckPath = "dockerfile", ptr("docker/Dockerfile"), "/"
	out, errOut, err := runRoot(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{folderApp}, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(d, nil),
			m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentEnvVar{
				{UID: "e-1", Key: "NODE_ENV"},
				{UID: "e-2", Key: "DATABASE_URL", IsSecret: true},
				{UID: "e-3", Key: "STRIPE_KEY"},
			}, nil),
			m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e-1").Return(api.DeploymentEnvVar{Value: "production\n\"quoted\" \\ \t\u007f é"}, nil),
			m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e-3").Return(api.DeploymentEnvVar{Value: "pk"}, nil),
		)
	}, "--token", "tok", "--ws", "acme", "config", "pull", "-", "--deployment", "my-app", "--include-env")
	require.NoError(t, err)
	assert.Contains(t, out, "# Deploy settings pulled from my-app. Reference: https://github.com/cloverworks-hq/rumpty-cli/blob/master/docs/rumpty-toml.md\n")
	assert.NotContains(t, out, "DATABASE_URL")
	assert.NotContains(t, out, "STRIPE_KEY")
	assert.NotContains(t, out, "pk")
	assert.Contains(t, errOut, "Warning: left out of rumpty.toml: STRIPE_KEY looks like a secret")
	cfg, err := rumptytoml.Parse([]byte(out))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"NODE_ENV": "production\n\"quoted\" \\ \t\u007f é"}, cfg.Env)
	assert.Equal(t, rumptytoml.Build{Method: ptr("dockerfile"), Dockerfile: ptr("docker/Dockerfile"), Command: ptr("npm run build")}, cfg.Build)
	assert.Nil(t, cfg.Health.Path)
	data, err := os.ReadFile(filepath.Join(dir, "rumpty.toml"))
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data))
}

func TestConfigPull_buildMethod(t *testing.T) {
	tests := []struct {
		name, method string
		dockerfile   *string
		want         rumptytoml.Build
	}{
		{name: "railpack is the default", method: "railpack", dockerfile: ptr("Dockerfile")},
		{name: "default dockerfile path", method: "dockerfile", dockerfile: ptr("./Dockerfile"), want: rumptytoml.Build{Method: ptr("dockerfile")}},
		{name: "custom dockerfile path", method: "dockerfile", dockerfile: ptr("./docker/Dockerfile.prod"), want: rumptytoml.Build{Method: ptr("dockerfile"), Dockerfile: ptr("docker/Dockerfile.prod")}},
		{name: "older server without a dockerfile path", method: "dockerfile"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := api.Deployment{UID: "dep-1", Slug: "my-app", BuildMethod: tc.method, DockerfilePath: tc.dockerfile}
			out, errOut, err := runRoot(t, func(m *mocks.MockClientAPIMockRecorder) {
				gomock.InOrder(
					m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
					m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{folderApp}, nil),
					m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(d, nil),
				)
			}, "--token", "tok", "--ws", "acme", "config", "pull", "-", "--deployment", "my-app")
			require.NoError(t, err)
			assert.NotContains(t, errOut, "Warning")
			cfg, err := rumptytoml.Parse([]byte(out))
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.Build)
		})
	}
}

func TestConfigPull_unlinkedFolderNeedsADeployment(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	_, _, err := runRoot(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil)
	}, "--token", "tok", "config", "pull", dir)
	require.ErrorContains(t, err, "this folder is not linked to a deployment; pass --deployment <name>")
}

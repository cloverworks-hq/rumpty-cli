package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

var repoApp = api.Deployment{UID: "dep-1", Slug: "my-app", RepoURL: "https://github.com/acme/app"}
var imageApp = api.Deployment{UID: "dep-2", Slug: "pg-ui"}

func runDeployIn(t *testing.T, stdin string, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	setup(mock.EXPECT())
	var out, errOut bytes.Buffer
	rt.Streams.In = strings.NewReader(stdin)
	rt.Streams.Out, rt.Streams.ErrOut = &out, &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "--ws", "acme", "deploy"}, args...))
	err := root.Execute()
	return out.String(), errOut.String(), err
}

func TestDeployEnvLs_hidesValuesUnlessRevealed(t *testing.T) {
	vars := []api.DeploymentEnvVar{{UID: "e2", Key: "Z_KEY", MaskedValue: "••••", IsSecret: true}, {UID: "e1", Key: "A_KEY", MaskedValue: "••••"}}
	out, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(vars, nil)
	}, "env", "ls", "my-app")
	require.NoError(t, err)
	assert.Less(t, strings.Index(out, "A_KEY"), strings.Index(out, "Z_KEY"), "sorted by key")
	assert.Contains(t, out, "••••")
	assert.Contains(t, errOut, "--reveal")

	out, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(vars, nil)
		m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e1").Return(api.DeploymentEnvVar{Value: "alpha"}, nil)
		m.RevealDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e2").Return(api.DeploymentEnvVar{Value: "zulu"}, nil)
	}, "env", "ls", "my-app", "--reveal", "-o", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"key":"A_KEY","value":"alpha","is_secret":false},{"key":"Z_KEY","value":"zulu","is_secret":true}]`, out)
}

func boolPtr(b bool) *bool { return &b }

func TestDeployEnvSet_rebuildsARepoApp(t *testing.T) {
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "LOG_LEVEL", Value: "debug", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
		m.Redeploy(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a22b92-eff6-7000"}}, nil)
	}, "env", "set", "my-app", "LOG_LEVEL=debug")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Saved LOG_LEVEL on my-app")
	assert.Contains(t, errOut, "Rebuilding my-app to apply the change (run 01a22b92-eff6)")
}

func TestDeployEnvSet_restartsAnImageAppFromStdin(t *testing.T) {
	_, errOut, err := runDeployIn(t, "TOKEN=s3cret\n", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{imageApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-2").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-2", api.SetDeploymentEnvVarRequest{Key: "TOKEN", Value: "s3cret", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
		m.ApplyDeploymentEnv(gomock.Any(), "acme", "dep-2", gomock.Any()).Return(api.DeploymentOperation{}, nil)
	}, "env", "set", "pg-ui", "--from-stdin")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Restarting pg-ui with the new variables")
	assert.NotContains(t, errOut, "s3cret")
}

func TestDeployEnvSet_noApplyAndErrors(t *testing.T) {
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentEnvVar{}, nil)
	}, "env", "set", "my-app", "A=1", "--no-apply")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Apply with: rumpty deploy redeploy my-app")

	_, errOut, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "A", Value: "1", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "B", Value: "2", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, assert.AnError)
	}, "env", "set", "my-app", "A=1", "B=2")
	require.ErrorIs(t, err, assert.AnError)
	assert.Contains(t, errOut, "Saved before the error: A")

	_, _, err = runDeploy(t, func(*mocks.MockClientAPIMockRecorder) {}, "env", "set", "my-app", "bad key=1")
	require.ErrorContains(t, err, "isn't a valid name")
	assert.True(t, config.IsUsageError(err))

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentEnvVar{}, nil)
		m.Redeploy(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{}, &api.Error{StatusCode: 402, Message: "billing past due"})
	}, "env", "set", "my-app", "A=1")
	require.ErrorContains(t, err, "saved, but the rebuild to apply it didn't start: billing past due")
}

func TestDeployEnvSet_keepsEachVariablesSecretSetting(t *testing.T) {
	existing := []api.DeploymentEnvVar{{Key: "PUBLIC_URL", IsSecret: false}, {Key: "TOKEN", IsSecret: true}}
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(existing, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "PUBLIC_URL", Value: "https://a", IsSecret: boolPtr(false)}).Return(api.DeploymentEnvVar{}, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "TOKEN", Value: "t2", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "NEW", Value: "n", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
	}, "env", "set", "my-app", "PUBLIC_URL=https://a", "TOKEN=t2", "NEW=n", "--no-apply")
	require.NoError(t, err)

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(existing, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "TOKEN", Value: "t3", IsSecret: boolPtr(false)}).Return(api.DeploymentEnvVar{}, nil)
	}, "env", "set", "my-app", "TOKEN=t3", "--plain", "--no-apply")
	require.NoError(t, err)
}

func TestDeployEnvSet_skipsEmptyStdinValues(t *testing.T) {
	_, errOut, err := runDeployIn(t, "A=1\nEMPTY=\n", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(nil, nil)
		m.SetDeploymentEnvVar(gomock.Any(), "acme", "dep-1", api.SetDeploymentEnvVarRequest{Key: "A", Value: "1", IsSecret: boolPtr(true)}).Return(api.DeploymentEnvVar{}, nil)
	}, "env", "set", "my-app", "--from-stdin", "--no-apply")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Skipped empty values: EMPTY")
}

func TestDeployEnvUnset(t *testing.T) {
	vars := []api.DeploymentEnvVar{{UID: "e1", Key: "A"}, {UID: "e2", Key: "B"}}
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(vars, nil)
	}, "env", "unset", "my-app", "A", "NOPE")
	require.ErrorContains(t, err, "no variable named NOPE; nothing was removed")

	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.ListDeploymentEnvVars(gomock.Any(), "acme", "dep-1").Return(vars, nil)
		m.DeleteDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e1").Return(nil)
		m.DeleteDeploymentEnvVar(gomock.Any(), "acme", "dep-1", "e2").Return(nil)
		m.Redeploy(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{}, nil)
	}, "env", "unset", "my-app", "A", "B")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Removed A, B from my-app")
	assert.Contains(t, errOut, "Rebuilding my-app")
}

func TestDeployRedeployAndRestart(t *testing.T) {
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.Redeploy(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a22b92-eff6-7000"}}, nil)
	}, "redeploy", "my-app")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Deploying my-app (run 01a22b92-eff6)")
	assert.Contains(t, errOut, "rumpty deploy logs my-app -f")

	_, errOut, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.RestartDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{}, nil)
	}, "restart", "my-app")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Restart of my-app queued")

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil)
		m.RestartDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{}, &api.Error{StatusCode: 409, Message: "deployment is not running"})
	}, "restart", "my-app")
	require.ErrorContains(t, err, "deployment is not running")
}

func TestDeployRedeploy_followShowsProgressUnlessLogs(t *testing.T) {
	follow := func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{repoApp}, nil).Times(2)
		m.Redeploy(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a22b92-eff6-7000"}}, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "01a22b92-eff6-7000", Status: "ready"}}, nil)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a22b92-eff6-7000").Return([]api.DeploymentLogLine{
			{UID: "1", Stream: "stdout", Message: "#6 sha256:abc 13.63MB / 235.31MB"},
			{UID: "2", Stream: "progress", Message: "Build completed."},
		}, nil)
	}
	out, errOut, err := runDeploy(t, follow, "redeploy", "my-app", "--follow")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Regexp(t, `› Building application +Build completed\n`, errOut)
	assert.Contains(t, errOut, "✓ Deployment successful\n")

	out, _, err = runDeploy(t, follow, "redeploy", "my-app", "--follow", "--logs")
	require.NoError(t, err)
	assert.Equal(t, "#6 sha256:abc 13.63MB / 235.31MB\nBuild completed.\n", out)

	_, _, err = runDeploy(t, nil, "redeploy", "my-app", "--logs")
	require.ErrorContains(t, err, "--logs needs --follow")
	assert.True(t, config.IsUsageError(err))
	_, _, err = runDeploy(t, nil, "rollback", "my-app", "--run", "01a17806-c", "--logs")
	require.ErrorContains(t, err, "--logs needs --follow")
}

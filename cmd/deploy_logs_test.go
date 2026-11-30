package commands

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runDeploy(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out, errOut bytes.Buffer
	rt.Streams.Out = &out
	rt.Streams.ErrOut = &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "--ws", "acme", "deploy"}, args...))
	err := root.Execute()
	return out.String(), errOut.String(), err
}

var testRuns = []api.DeploymentRun{
	{UID: "01a1edf7-aaaa", Status: "ready", Trigger: "git_push", CommitMessage: "Fix login\n\nlonger body", CreatedAt: "2026-11-18T09:22:40Z"},
	{UID: "01a17806-bbbb", Status: "failed", Trigger: "manual", CreatedAt: "2026-10-26T11:43:43Z", LastFailure: "build failed"},
	{UID: "01a17806-cccc", Status: "ready", Trigger: "manual", CreatedAt: "2026-10-25T11:43:43Z"},
}

func expectRuns(m *mocks.MockClientAPIMockRecorder) {
	m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Name: "My App", Slug: "my-app"}}, nil)
	m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(testRuns, nil)
}

func TestDeployLogs_latestRun(t *testing.T) {
	out, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa").Return([]api.DeploymentLogLine{
			{Message: "Cloning repository.", OccurredAt: "2026-11-18T09:22:46Z"},
			{Message: "Build completed.\n", OccurredAt: "2026-11-18T09:23:36Z"},
		}, nil)
	}, "logs", "my-app")
	require.NoError(t, err)
	assert.Contains(t, out, "Cloning repository.")
	assert.Contains(t, out, "Build completed.")
	assert.Contains(t, errOut, `Run 01a1edf7-aaaa · ready · git push`)
	assert.Contains(t, errOut, `"Fix login"`)
	assert.NotContains(t, errOut, "longer body")
}

func TestDeployLogs_findsByDisplayName(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa").Return(nil, nil)
	}, "logs", "my app")
	require.NoError(t, err)
}

func TestDeployLogs_failedRunPrintsLogsAndFails(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a17806-bbbb").Return([]api.DeploymentLogLine{{Message: "boom"}}, nil)
	}, "logs", "my-app", "--run", "01a17806-b")
	require.ErrorContains(t, err, "run 01a17806-bbbb failed: build failed")
	assert.Contains(t, out, "boom")
}

func TestDeployLogs_expiredLogs(t *testing.T) {
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a17806-cccc").Return([]api.DeploymentLogLine{}, nil)
	}, "logs", "my-app", "--run", "01a17806-c")
	require.NoError(t, err)
	assert.Contains(t, errOut, "kept for 30 days")
}

func TestDeployLogs_ambiguousNameAndAPIErrors(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "a", Name: "API", Slug: "api-1"}, {UID: "b", Name: "api", Slug: "api-2"}}, nil)
	}, "logs", "Api")
	require.ErrorContains(t, err, "matches 2 deployments (api-1, api-2); use the slug")

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return(nil, assert.AnError)
	}, "logs", "my-app")
	require.ErrorIs(t, err, assert.AnError)

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa").Return(nil, assert.AnError)
	}, "logs", "my-app")
	require.ErrorIs(t, err, assert.AnError)
}

func TestDeployLogs_runErrors(t *testing.T) {
	for _, tc := range []struct{ run, want string }{
		{"01a1", "at least 8 characters"},
		{"01a17806", "matches 2 runs"},
		{"deadbeef", `run "deadbeef" not found`},
	} {
		_, _, err := runDeploy(t, expectRuns, "logs", "my-app", "--run", tc.run)
		require.ErrorContains(t, err, tc.want, tc.run)
	}
}

func TestDeployLogs_noRunsAndUnknownDeployment(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{}, nil)
	}, "logs", "my-app")
	require.ErrorContains(t, err, "my-app has no deploys yet")

	_, _, err = runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	}, "logs", "nope")
	require.ErrorContains(t, err, `deployment "nope" not found in workspace acme`)
}

func TestDeployLogs_json(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa").Return([]api.DeploymentLogLine{{UID: "l1", Message: "hi"}}, nil)
	}, "logs", "my-app", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"message": "hi"`)
	assert.NotContains(t, out, "Run 01a1edf7", "the summary goes to stderr so JSON stays clean")
}

func TestDeployRuns_tableAndJSON(t *testing.T) {
	out, _, err := runDeploy(t, expectRuns, "runs", "my-app")
	require.NoError(t, err)
	for _, want := range []string{"RUN", "01a1edf7-aaaa", "ready", "git push", "Fix login", "01a17806-bbbb", "01a17806-cccc", "failed"} {
		assert.Contains(t, out, want)
	}

	out, _, err = runDeploy(t, expectRuns, "runs", "my-app", "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"uid": "01a1edf7-aaaa"`)
}

func TestDeployLogs_usageErrors(t *testing.T) {
	_, _, err := runDeploy(t, nil, "logs")
	require.ErrorContains(t, err, "accepts 1 arg(s), received 0")
	_, _, err = runDeploy(t, nil, "logs", "my-app", "-o", "yaml")
	require.ErrorContains(t, err, "unknown output format")
}

func TestDeployLogs_appCantTakeARun(t *testing.T) {
	_, _, err := runDeploy(t, nil, "logs", "my-app", "--app", "--run", "01a1edf7")
	require.ErrorContains(t, err, "can't be combined with --run")
	assert.True(t, config.IsUsageError(err))
}

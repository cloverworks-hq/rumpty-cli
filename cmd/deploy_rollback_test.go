package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func TestDeployRollback_withYes(t *testing.T) {
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.RollbackDeployment(gomock.Any(), "acme", "dep-1", "01a17806-cccc", gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a22bc2-d9c2-7000"}}, nil)
	}, "rollback", "my-app", "--run", "01a17806-c", "--yes")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Rolling my-app back to run 01a17806-cccc (run 01a22bc2-d9c2)")
}

func TestDeployRollback_refusals(t *testing.T) {
	_, _, err := runDeploy(t, nil, "rollback", "my-app")
	require.ErrorContains(t, err, "--run is required")
	assert.True(t, config.IsUsageError(err))

	// No terminal and no --yes: never calls the rollback API.
	_, _, err = runDeploy(t, expectRuns, "rollback", "my-app", "--run", "01a17806-c")
	require.ErrorContains(t, err, "refusing to roll back my-app without confirmation; pass --yes")

	_, _, err = runDeploy(t, expectRuns, "rollback", "my-app", "--run", "01a17806-b", "--yes")
	require.ErrorContains(t, err, "run 01a17806-bbbb is failed; only a run that deployed successfully can be rolled back to")

	_, _, err = runDeploy(t, expectRuns, "rollback", "my-app", "--run", "01a17806", "--yes")
	require.ErrorContains(t, err, "matches 2 runs")
}

func TestDeployRollback_refusesACanceledRun(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
		m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "01a22b92-eff6-x", Status: "canceled"}}, nil)
	}, "rollback", "my-app", "--run", "01a22b92-eff6", "--yes")
	require.ErrorContains(t, err, "is canceled; only a run that deployed successfully")
}

func TestDeployRollback_alreadyServing(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.RollbackDeployment(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa", gomock.Any()).Return(api.DeploymentOperation{}, &api.Error{StatusCode: 400, Message: "This run is already serving the current app version."})
	}, "rollback", "my-app", "--run", "01a1edf7", "--yes")
	require.ErrorContains(t, err, "already serving")
}

func TestDeployRollback_apiError(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		expectRuns(m)
		m.RollbackDeployment(gomock.Any(), "acme", "dep-1", "01a1edf7-aaaa", gomock.Any()).Return(api.DeploymentOperation{}, &api.Error{StatusCode: 400, Message: "This run does not have a deployable artifact."})
	}, "rollback", "my-app", "--run", "01a1edf7", "--yes")
	require.ErrorContains(t, err, "does not have a deployable artifact")
}

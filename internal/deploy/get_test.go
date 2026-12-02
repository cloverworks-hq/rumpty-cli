package deploy_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/deploy"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func getDetails() api.Deployment {
	d := testDeployment()
	d.PlanName = "Launch"
	d.CPULimitMillis = 1000
	d.MemoryMiB = 512
	d.AppType = "node"
	d.BuildMethod = "buildpack"
	d.Port = 8080
	d.AutoDeployEnabled = true
	d.GitRepoFullName = "acme/cryptotax"
	d.MinReplicas, d.MaxReplicas, d.CurrentReplicas = 1, 3, 2
	d.Previews = []api.DeploymentPreview{{UID: "pv-1", PRNumber: 42, Branch: "fix-login", Status: "ready", PublicURL: "https://pr-42.example.app"}}
	return d
}

func manyRuns(n int) []api.DeploymentRun {
	runs := make([]api.DeploymentRun, n)
	for i := range runs {
		runs[i] = api.DeploymentRun{UID: "01a1edf7000" + string(rune('a'+i)) + "-run", Status: "ready", Trigger: "git_push", CreatedAt: "2026-11-18T09:22:40Z"}
	}
	return runs
}

func expectGet(m *mocks.MockClientAPI, runs []api.DeploymentRun) {
	m.EXPECT().ListDeployments(gomock.Any(), "prod-team").Return([]api.Deployment{testDeployment()}, nil)
	m.EXPECT().GetDeployment(gomock.Any(), "prod-team", "dep-1").Return(getDetails(), nil)
	m.EXPECT().ListDeploymentRuns(gomock.Any(), "prod-team", "dep-1").Return(runs, nil)
}

func TestGet_showsDetailsRunsAndPreviews(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectGet(mock, manyRuns(2))
	rt, out := newDeployRuntime(t, mock)

	require.NoError(t, deploy.Get(context.Background(), rt, "cryptotax", term.OutputTable))
	s := out.String()
	for _, want := range []string{"cryptotax", "updating", "Launch (1 vCPU, 512 MiB)", "2 running (min 1, max 3)",
		"acme/cryptotax", "8080", "on", "https://cryptotax.rumptycloud.app", "RUN", "#42", "fix-login", "https://pr-42.example.app"} {
		assert.Contains(t, s, want)
	}
}

func TestGet_limitsToFiveRuns(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectGet(mock, manyRuns(8))
	rt, out := newDeployRuntime(t, mock)

	require.NoError(t, deploy.Get(context.Background(), rt, "cryptotax", term.OutputTable))
	assert.Contains(t, out.String(), "01a1edf7000")
	assert.NotContains(t, out.String(), "01a1edf7000f")
}

func TestGet_noRuns(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectGet(mock, nil)
	rt, out := newDeployRuntime(t, mock)

	require.NoError(t, deploy.Get(context.Background(), rt, "cryptotax", term.OutputTable))
	assert.Contains(t, out.String(), "No deploys yet.")
}

func TestGet_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectGet(mock, manyRuns(8))
	rt, out := newDeployRuntime(t, mock)

	require.NoError(t, deploy.Get(context.Background(), rt, "cryptotax", term.OutputJSON))
	var got map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, "cryptotax", got["slug"])
	assert.Len(t, got["recent_runs"], 5)
	assert.Len(t, got["previews"], 1)
}

func TestGet_notFound(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "prod-team").Return(nil, nil)
	rt, _ := newDeployRuntime(t, mock)

	err := deploy.Get(context.Background(), rt, "nope", term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

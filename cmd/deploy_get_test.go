package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
)

func TestDeployGet_wiring(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Name: "My App", Slug: "my-app"}}, nil)
		m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(api.Deployment{UID: "dep-1", Name: "My App", Slug: "my-app", Status: "active"}, nil)
		m.ListRecentDeploymentRuns(gomock.Any(), "acme", "dep-1", 5).Return(testRuns, nil)
		m.GetDeploymentActivity(gomock.Any(), "acme", "dep-1", 7).Return([]api.DeploymentActivityDay{{Date: "2026-11-18", Count: 2, Succeeded: 1, Failed: 1}}, nil)
	}, "get", "my-app")
	require.NoError(t, err)
	assert.Contains(t, out, "My App")
	assert.Contains(t, out, "01a1edf7-aaaa")
	assert.Contains(t, out, "2026-11-18")
}

func TestDeployGet_missingName(t *testing.T) {
	_, _, err := runDeploy(t, nil, "get")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing deployment name")
}

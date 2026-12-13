//go:build unix

package commands

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
)

func TestDeployFolder_ctrlCWhileBuildingDetaches(t *testing.T) {
	dir := appFolder(t, map[string]string{"index.js": "x"})
	linkFolder(t, dir)
	_, errOut, err := runDeployFolder(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListWorkspaces(gomock.Any()).Return(folderWorkspaces, nil),
			m.GetDeployment(gomock.Any(), "acme", "dep-1").Return(folderApp, nil),
			m.CreateDeploymentSource(gomock.Any(), "acme", gomock.Any()).Return(api.DeploymentSourceRegistration{Source: api.DeploymentSource{UID: "src-1", Status: "ready"}}, nil),
			m.DeploySource(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any()).Return(api.DeploymentOperation{Run: &api.DeploymentRun{UID: "01a30000-cccc-7000"}}, nil),
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{folderApp}, nil),
			m.ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "01a30000-cccc-7000", Status: "building"}}, nil),
		)
		m.StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "01a30000-cccc-7000", gomock.Any()).DoAndReturn(
			func(ctx context.Context, _, _, _ string, _ func(api.DeploymentLogLine)) error {
				if err := sendCtrlC(); err != nil {
					t.Error(err)
				}
				<-ctx.Done()
				return ctx.Err()
			})
	}, dir)
	requireInterrupted(t, err, "Stopped waiting. The deploy of my-app is still running.\nCheck with: rumpty deploy logs my-app -f --ws acme\n")
	assert.NotContains(t, errOut, "Live at")
}

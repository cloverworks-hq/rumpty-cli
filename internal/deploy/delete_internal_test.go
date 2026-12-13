package deploy

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func runInteractiveDelete(t *testing.T, answer string, setup func(*mocks.MockClientAPIMockRecorder)) (string, string, error) {
	t.Helper()
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	setup(mock.EXPECT())
	var out, errOut bytes.Buffer
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{In: strings.NewReader(answer), Out: &out, ErrOut: &errOut},
		APIClient: mock,
	}
	err := deleteDeployment(context.Background(), rt, t.TempDir(), true, "my-app", DeleteOptions{})
	return out.String(), errOut.String(), err
}

func TestDelete_confirmed(t *testing.T) {
	_, errOut, err := runInteractiveDelete(t, "y\n", func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{UID: "op-1", Status: "succeeded"}, nil),
		)
	})
	require.NoError(t, err)
	assert.Contains(t, errOut, "Delete deployment my-app in workspace acme? Its app, runs and uploaded sources are removed. This can't be undone. [y/N]")
	assert.Contains(t, errOut, "Deleted my-app")
}

func TestDelete_declined(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", ""} {
		_, errOut, err := runInteractiveDelete(t, answer, func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
		})
		require.NoError(t, err, "answer %q", answer)
		assert.Contains(t, errOut, "Cancelled")
	}
}

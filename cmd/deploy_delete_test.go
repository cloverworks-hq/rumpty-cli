package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
)

var deleteDeployments = []api.Deployment{{UID: "dep-1", Name: "My App", Slug: "my-app"}, {UID: "dep-2", Slug: "other"}}

func linkedTo(t *testing.T, deploymentUID string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".rumpty"), 0o750))
	link := filepath.Join(dir, ".rumpty", "project.json")
	require.NoError(t, os.WriteFile(link, []byte(`{"version":1,"workspace":"ws-1","deployment":"`+deploymentUID+`"}`), 0o600))
	t.Chdir(dir)
	return link
}

func TestDeployDelete_withYesWaitsAndRemovesTheMatchingLink(t *testing.T) {
	link := linkedTo(t, "dep-1")
	out, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{UID: "op-1", Status: "succeeded"}, nil),
		)
	}, "rm", "My App", "--yes")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "Removed .rumpty/project.json, which linked this folder to the deployment")
	assert.Contains(t, errOut, "Deleted my-app")
	assert.NoFileExists(t, link)
}

func TestDeployDelete_keepsALinkToAnotherDeployment(t *testing.T) {
	link := linkedTo(t, "dep-2")
	_, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
		)
	}, "delete", "dep-1", "--yes", "--detach")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Deleting my-app in the background")
	assert.Contains(t, errOut, "rumpty ops get op-1 --ws acme")
	assert.NotContains(t, errOut, "project.json")
	assert.FileExists(t, link)
}

func TestDeployDelete_json(t *testing.T) {
	linkedTo(t, "dep-1")
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{UID: "op-1", Status: "succeeded"}, nil),
		)
	}, "rm", "my-app", "--yes", "--json")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, map[string]any{
		"deployment": "dep-1", "slug": "my-app", "workspace": "acme",
		"operation_id": "op-1", "status": "succeeded", "unlinked": true,
	}, got)
}

func TestDeployDelete_refusesWithoutATerminal(t *testing.T) {
	link := linkedTo(t, "dep-1")
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil)
	}, "rm", "my-app")
	require.ErrorContains(t, err, "refusing to delete deployment my-app without confirmation; pass --yes to skip the prompt")
	assert.FileExists(t, link)
}

func TestDeployDelete_notFound(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil)
	}, "rm", "nope", "--yes")
	require.ErrorContains(t, err, `deployment "nope" not found in workspace acme`)
}

func TestDeployDelete_apiError(t *testing.T) {
	link := linkedTo(t, "dep-1")
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{}, &api.Error{StatusCode: 403, Message: "you don't have permission to delete deployments"}),
		)
	}, "rm", "my-app", "--yes")
	require.ErrorContains(t, err, "delete deployment my-app: you don't have permission to delete deployments")
	assert.FileExists(t, link)
}

func TestDeployDelete_operationFailed(t *testing.T) {
	_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{UID: "op-1", Status: "failed"}, nil),
		)
	}, "rm", "my-app", "--yes")
	require.ErrorContains(t, err, "deleting my-app failed; see rumpty ops get op-1 --ws acme")
}

func TestDeployDelete_missingArgument(t *testing.T) {
	_, _, err := runDeploy(t, nil, "rm")
	require.ErrorContains(t, err, "missing deployment name")
}

func TestDeployDelete_failedAtOnce(t *testing.T) {
	out, errOut, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "failed"}, nil),
		)
	}, "rm", "my-app", "--yes", "--json")
	require.ErrorContains(t, err, "deleting my-app failed; see rumpty ops get op-1 --ws acme")
	assert.NotContains(t, errOut, "Deleted")
	assert.Contains(t, out, `"status": "failed"`)
}

func TestDeployDelete_jsonWhenTheWaitFails(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{UID: "op-1", Status: "failed"}, nil),
		)
	}, "rm", "my-app", "--yes", "--json")
	require.ErrorContains(t, err, "deleting my-app failed")
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "op-1", got["operation_id"])
	assert.Equal(t, "failed", got["status"])
}

func TestDeployDelete_keepsAMalformedLink(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".rumpty"), 0o750))
	link := filepath.Join(dir, ".rumpty", "project.json")
	require.NoError(t, os.WriteFile(link, []byte(`not json`), 0o600))
	t.Chdir(dir)
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
		)
	}, "rm", "my-app", "--yes", "--detach", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"unlinked": false`)
	assert.FileExists(t, link)
}

func TestDeployDelete_isNotAFolderDeploy(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"rm", "delete", "x"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name), 0o750))
	}
	t.Chdir(dir)
	for _, sub := range []string{"rm", "delete"} {
		_, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDeployments(gomock.Any(), "acme").Return(deleteDeployments, nil)
		}, sub, "x", "--yes")
		require.ErrorContains(t, err, `deployment "x" not found in workspace acme`, sub)
	}
}

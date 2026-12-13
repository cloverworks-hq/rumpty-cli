package api

import (
	"context"
	"net/url"
)

// DeploymentEnvVar is one environment variable of a deployment. The value is
// only returned by RevealDeploymentEnvVar.
type DeploymentEnvVar struct {
	UID         string `json:"uid"`
	Key         string `json:"key"`
	IsSecret    bool   `json:"is_secret"`
	MaskedValue string `json:"masked_value"`
	Value       string `json:"value,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// SetDeploymentEnvVarRequest is the body for creating or updating a variable.
type SetDeploymentEnvVarRequest struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret *bool  `json:"is_secret,omitempty"`
}

// DeploymentOperation is returned when a deploy, restart, env apply or delete
// is queued.
type DeploymentOperation struct {
	OperationID string         `json:"operation_id"`
	Status      string         `json:"status"`
	Run         *DeploymentRun `json:"run,omitempty"`
	Deployment  *Deployment    `json:"deployment,omitempty"`
}

func deploymentPath(uid string, rest ...string) string {
	p := "/v1/deployments/" + url.PathEscape(uid)
	for _, r := range rest {
		p += "/" + url.PathEscape(r)
	}
	return p
}

func (c *Client) ListDeploymentEnvVars(ctx context.Context, workspace, deploymentUID string) ([]DeploymentEnvVar, error) {
	var data []DeploymentEnvVar
	if err := c.getWithOptions(ctx, deploymentPath(deploymentUID, "env-vars"), &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []DeploymentEnvVar{}, nil
	}
	return data, nil
}

func (c *Client) RevealDeploymentEnvVar(ctx context.Context, workspace, deploymentUID, envUID string) (DeploymentEnvVar, error) {
	var data DeploymentEnvVar
	err := c.post(ctx, deploymentPath(deploymentUID, "env-vars", envUID, "reveal"), struct{}{}, &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

func (c *Client) SetDeploymentEnvVar(ctx context.Context, workspace, deploymentUID string, req SetDeploymentEnvVarRequest) (DeploymentEnvVar, error) {
	var data DeploymentEnvVar
	err := c.put(ctx, deploymentPath(deploymentUID, "env-vars"), req, &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

func (c *Client) DeleteDeploymentEnvVar(ctx context.Context, workspace, deploymentUID, envUID string) error {
	return c.deleteWithOptions(ctx, deploymentPath(deploymentUID, "env-vars", envUID), nil, workspaceRequestOptions(workspace, ""))
}

// ApplyDeploymentEnv restarts an image deployment with its current
// variables. Deployments built from a repository need a redeploy instead.
func (c *Client) ApplyDeploymentEnv(ctx context.Context, workspace, deploymentUID, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, deploymentPath(deploymentUID, "apply-env"), struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// Redeploy builds and deploys the deployment's branch again.
func (c *Client) Redeploy(ctx context.Context, workspace, deploymentUID, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, deploymentPath(deploymentUID, "deploy"), struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// RestartDeployment restarts the running app without rebuilding it.
func (c *Client) RestartDeployment(ctx context.Context, workspace, deploymentUID, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, deploymentPath(deploymentUID, "restart"), struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// RollbackDeployment deploys an earlier run's image again, without
// rebuilding. It starts a new run.
func (c *Client) RollbackDeployment(ctx context.Context, workspace, deploymentUID, runUID, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, deploymentPath(deploymentUID, "runs", runUID, "deploy"), struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

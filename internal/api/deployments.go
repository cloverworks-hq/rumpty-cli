package api

import (
	"context"
	"net/url"
)

// Deployment is one RumptyCloud deployment as the API returns it.
type Deployment struct {
	UID                    string `json:"uid"`
	Name                   string `json:"name"`
	Slug                   string `json:"slug"`
	Status                 string `json:"status"`
	DisplayStatus          string `json:"display_status,omitempty"`
	PlanSlug               string `json:"plan_slug"`
	PlanName               string `json:"plan_name,omitempty"`
	CPULimitMillis         int64  `json:"cpu_limit_millis,omitempty"`
	MemoryMiB              int64  `json:"memory_mib,omitempty"`
	MonthlyPriceCents      int64  `json:"monthly_price_cents,omitempty"`
	Currency               string `json:"currency,omitempty"`
	RepoURL                string `json:"repo_url"`
	GitProvider            string `json:"git_provider,omitempty"`
	GitRepoFullName        string `json:"git_repo_full_name,omitempty"`
	Branch                 string `json:"branch"`
	RootDirectory          string `json:"root_directory,omitempty"`
	AppType                string `json:"app_type"`
	BuildMethod            string `json:"build_method"`
	BuildCommand           string `json:"build_command,omitempty"`
	StartCommand           string `json:"start_command,omitempty"`
	HealthCheckPath        string `json:"health_check_path,omitempty"`
	Port                   int    `json:"port"`
	AutoDeployEnabled      bool   `json:"auto_deploy_enabled"`
	SecurityScanEnabled    bool   `json:"security_scan_enabled"`
	PreviewAppsEnabled     bool   `json:"preview_apps_enabled"`
	ArtifactRetention      int    `json:"artifact_retention"`
	VolumeMountPath        string `json:"volume_mount_path,omitempty"`
	VolumeSizeGiB          int    `json:"volume_size_gib,omitempty"`
	ScaleToZeroEnabled     bool   `json:"scale_to_zero_enabled,omitempty"`
	MinReplicas            int    `json:"min_replicas,omitempty"`
	MaxReplicas            int    `json:"max_replicas,omitempty"`
	CurrentReplicas        int    `json:"current_replicas,omitempty"`
	AppUID                 string `json:"app_uid,omitempty"`
	CustomDomain           string `json:"custom_domain,omitempty"`
	LastRunUID             string `json:"last_run_uid,omitempty"`
	LastRunStatus          string `json:"last_run_status,omitempty"`
	PublicURL              string `json:"public_url,omitempty"`
	DefaultPublicURL       string `json:"default_public_url,omitempty"`
	CreatedAt              string `json:"created_at"`
	LastFailure            string `json:"last_failure,omitempty"`
	EnvChangesPending      bool   `json:"env_changes_pending,omitempty"`
	EnvChangesRequireBuild bool   `json:"env_changes_require_build,omitempty"`
}

// ListDeployments returns the workspace's deployments, newest first.
func (c *Client) ListDeployments(ctx context.Context, workspace string) ([]Deployment, error) {
	var data []Deployment
	opts := requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
		},
	}
	if err := c.getWithOptions(ctx, "/v1/deployments", &data, opts); err != nil {
		return nil, err
	}
	if data == nil {
		return []Deployment{}, nil
	}
	return data, nil
}

// DeploymentRun is one build and deploy of a deployment.
type DeploymentRun struct {
	UID           string `json:"uid"`
	DeploymentUID string `json:"deployment_uid"`
	Trigger       string `json:"trigger"`
	Status        string `json:"status"`
	Branch        string `json:"branch,omitempty"`
	CommitSHA     string `json:"commit_sha,omitempty"`
	CommitMessage string `json:"commit_message,omitempty"`
	CreatedAt     string `json:"created_at"`
	FinishedAt    string `json:"finished_at,omitempty"`
	LastFailure   string `json:"last_failure,omitempty"`
}

// DeploymentLogLine is one line of a run's build and deploy log.
type DeploymentLogLine struct {
	UID        string `json:"uid"`
	RunUID     string `json:"run_uid"`
	Step       string `json:"step,omitempty"`
	Stream     string `json:"stream,omitempty"`
	Instance   string `json:"instance,omitempty"`
	Message    string `json:"message"`
	OccurredAt string `json:"occurred_at"`
}

// ListDeploymentRuns returns a deployment's runs, newest first.
func (c *Client) ListDeploymentRuns(ctx context.Context, workspace, deploymentUID string) ([]DeploymentRun, error) {
	var data []DeploymentRun
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/runs"
	if err := c.getWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []DeploymentRun{}, nil
	}
	return data, nil
}

// ListDeploymentRunLogs returns a run's log lines, oldest first.
func (c *Client) ListDeploymentRunLogs(ctx context.Context, workspace, deploymentUID, runUID string) ([]DeploymentLogLine, error) {
	var data []DeploymentLogLine
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/runs/" + url.PathEscape(runUID) + "/logs"
	if err := c.getWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []DeploymentLogLine{}, nil
	}
	return data, nil
}

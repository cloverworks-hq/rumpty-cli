package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const BuildMethodField = ""

// Deployment is one RumptyCloud deployment as the API returns it.
type Deployment struct {
	UID                 string `json:"uid"`
	Name                string `json:"name"`
	Slug                string `json:"slug"`
	Status              string `json:"status"`
	DisplayStatus       string `json:"display_status,omitempty"`
	PlanSlug            string `json:"plan_slug"`
	PlanName            string `json:"plan_name,omitempty"`
	CPULimitMillis      int64  `json:"cpu_limit_millis,omitempty"`
	MemoryMiB           int64  `json:"memory_mib,omitempty"`
	MonthlyPriceCents   int64  `json:"monthly_price_cents,omitempty"`
	Currency            string `json:"currency,omitempty"`
	RepoURL             string `json:"repo_url"`
	GitProvider         string `json:"git_provider,omitempty"`
	GitRepoFullName     string `json:"git_repo_full_name,omitempty"`
	Branch              string `json:"branch"`
	RootDirectory       string `json:"root_directory,omitempty"`
	AppType             string `json:"app_type"`
	BuildMethod         string `json:"build_method"`
	BuildCommand        string `json:"build_command,omitempty"`
	StartCommand        string `json:"start_command,omitempty"`
	HealthCheckPath     string `json:"health_check_path,omitempty"`
	Port                int    `json:"port"`
	AutoDeployEnabled   bool   `json:"auto_deploy_enabled"`
	SecurityScanEnabled bool   `json:"security_scan_enabled"`
	PreviewAppsEnabled  bool   `json:"preview_apps_enabled"`
	ArtifactRetention   int    `json:"artifact_retention"`
	VolumeMountPath     string `json:"volume_mount_path,omitempty"`
	VolumeSizeGiB       int    `json:"volume_size_gib,omitempty"`
	ScaleToZeroEnabled  bool   `json:"scale_to_zero_enabled,omitempty"`
	MinReplicas         int    `json:"min_replicas,omitempty"`
	MaxReplicas         int    `json:"max_replicas,omitempty"`
	CurrentReplicas     int    `json:"current_replicas,omitempty"`
	// RunningReplicas is how many replicas are running now (0 while an app is
	// asleep). Older API versions leave it out.
	RunningReplicas        *int   `json:"running_replicas,omitempty"`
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

	// The fields below come back from a single-deployment request.
	VCPU                   int                  `json:"vcpu,omitempty"`
	HourlyPriceCents       int64                `json:"hourly_price_cents,omitempty"`
	HourlyPriceMicros      int64                `json:"hourly_price_micros,omitempty"`
	FreeAllowanceCount     int                  `json:"free_allowance_count,omitempty"`
	GitRepoID              string               `json:"git_repo_id,omitempty"`
	ScaleToZeroIdleMinutes int                  `json:"scale_to_zero_idle_minutes,omitempty"`
	TargetRequestRate      int                  `json:"target_request_rate,omitempty"`
	DockerfilePath         *string              `json:"dockerfile_path,omitempty"`
	Previews               []DeploymentPreview  `json:"previews,omitempty"`
	Crashloop              *DeploymentCrashloop `json:"crashloop,omitempty"`
}

// DeploymentPreview is a pull request preview of a deployment.
type DeploymentPreview struct {
	UID       string `json:"uid"`
	PRNumber  int    `json:"pr_number"`
	Branch    string `json:"branch"`
	Status    string `json:"status"`
	CommitSHA string `json:"commit_sha,omitempty"`
	PublicURL string `json:"public_url,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// DeploymentCrashloop is set while the platform holds a crashing app down.
type DeploymentCrashloop struct {
	State       string `json:"state"`
	Since       string `json:"since,omitempty"`
	Reason      string `json:"reason,omitempty"`
	NextRetryAt string `json:"next_retry_at,omitempty"`
}

// GetDeployment returns one deployment, including its previews.
func (c *Client) GetDeployment(ctx context.Context, workspace, uid string) (Deployment, error) {
	var data Deployment
	err := c.getWithOptions(ctx, "/v1/deployments/"+url.PathEscape(uid), &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

type UpdateDeploymentRequest struct {
	RootDirectory          *string `json:"root_directory,omitempty"`
	BuildMethod            *string `json:"-"`
	DockerfilePath         *string `json:"dockerfile_path,omitempty"`
	BuildCommand           *string `json:"build_command,omitempty"`
	StartCommand           *string `json:"start_command,omitempty"`
	Port                   *int    `json:"port,omitempty"`
	HealthCheckPath        *string `json:"health_check_path,omitempty"`
	MinReplicas            *int    `json:"min_replicas,omitempty"`
	MaxReplicas            *int    `json:"max_replicas,omitempty"`
	TargetRequestRate      *int    `json:"target_request_rate,omitempty"`
	ScaleToZeroEnabled     *bool   `json:"scale_to_zero_enabled,omitempty"`
	ScaleToZeroIdleMinutes *int    `json:"scale_to_zero_idle_minutes,omitempty"`
}

func (r *UpdateDeploymentRequest) MarshalJSON() ([]byte, error) {
	type fields UpdateDeploymentRequest
	data, err := json.Marshal((*fields)(r))
	if err != nil || r.BuildMethod == nil || BuildMethodField == "" {
		return data, err
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, err
	}
	body[BuildMethodField] = *r.BuildMethod
	return json.Marshal(body)
}

func (c *Client) UpdateDeployment(ctx context.Context, workspace, uid string, req *UpdateDeploymentRequest) (Deployment, error) {
	var data Deployment
	err := c.patch(ctx, deploymentPath(uid), req, &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

// DeleteDeployment deletes a deployment. The API marks it deleted at once and
// tears down the running app in the returned operation.
func (c *Client) DeleteDeployment(ctx context.Context, workspace, uid, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.deleteWithOptions(ctx, deploymentPath(uid), &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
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

// DeploymentActivityDay counts the runs a deployment started on one day.
type DeploymentActivityDay struct {
	Date      string `json:"date"`
	Count     int    `json:"count"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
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
	SourceUID     string `json:"source_uid,omitempty"`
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

// ListRecentDeploymentRuns returns a deployment's newest runs, at most limit of
// them, so a long history is not downloaded to show a few.
func (c *Client) ListRecentDeploymentRuns(ctx context.Context, workspace, deploymentUID string, limit int) ([]DeploymentRun, error) {
	var data []DeploymentRun
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/runs?page_size=" + strconv.Itoa(limit)
	if err := c.getWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []DeploymentRun{}, nil
	}
	return data, nil
}

// GetDeploymentActivity returns how many runs a deployment started on each of
// the last days days, oldest first. Days without a run are left out.
func (c *Client) GetDeploymentActivity(ctx context.Context, workspace, deploymentUID string, days int) ([]DeploymentActivityDay, error) {
	var data []DeploymentActivityDay
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/activity?days=" + strconv.Itoa(days)
	if err := c.getWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []DeploymentActivityDay{}, nil
	}
	return data, nil
}

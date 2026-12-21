package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
)

const (
	sourceStorageProvisioning = "source_storage_provisioning"
	maxErrorBodyBytes         = 4096
)

var sourceProvisioningDelays = []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second, 5 * time.Second, 7 * time.Second, 7 * time.Second}

type DeploymentPlan struct {
	UID                string `json:"uid,omitempty"`
	Name               string `json:"name"`
	Slug               string `json:"slug"`
	VCPU               int    `json:"vcpu"`
	CPULimitMillis     int    `json:"cpu_limit_millis,omitempty"`
	MemoryMiB          int    `json:"memory_mib"`
	IncludedEgressGiB  int    `json:"included_egress_gib,omitempty"`
	MonthlyPriceCents  int64  `json:"monthly_price_cents"`
	HourlyPriceMicros  int64  `json:"hourly_price_micros,omitempty"`
	Currency           string `json:"currency"`
	FreeAllowanceCount int    `json:"free_allowance_count,omitempty"`
	Available          bool   `json:"available"`
}

type DeploymentSourceGit struct {
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	Dirty  bool   `json:"dirty"`
}

type CreateDeploymentSourceRequest struct {
	SHA256     string               `json:"sha256"`
	SizeBytes  int64                `json:"size_bytes"`
	Deployment string               `json:"deployment,omitempty"`
	Git        *DeploymentSourceGit `json:"git,omitempty"`
}

type DeploymentSource struct {
	UID           string               `json:"uid"`
	Status        string               `json:"status"`
	SHA256        string               `json:"sha256"`
	SizeBytes     int64                `json:"size_bytes"`
	DeploymentUID string               `json:"deployment_uid,omitempty"`
	Git           *DeploymentSourceGit `json:"git,omitempty"`
	CreatedAt     string               `json:"created_at,omitempty"`
}

type SourceUpload struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt string            `json:"expires_at"`
}

type SourceDownload struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	Format    string `json:"format"`
}

type DeploymentSourceRegistration struct {
	Source DeploymentSource `json:"source"`
	Upload *SourceUpload    `json:"upload"`
}

type CreateDeploymentRequest struct {
	Name      string `json:"name"`
	PlanSlug  string `json:"plan_slug"`
	SourceUID string `json:"source_uid"`
	Port      int    `json:"port,omitempty"`
	DeployNow bool   `json:"deploy_now"`
}

type DeploySourceRequest struct {
	SourceUID     string `json:"source_uid"`
	CommitMessage string `json:"commit_message,omitempty"`
}

func (c *Client) ListDeploymentPlans(ctx context.Context) ([]DeploymentPlan, error) {
	data := []DeploymentPlan{}
	if err := c.get(ctx, "/v1/deployments/plans", &data); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *Client) CreateDeploymentSource(ctx context.Context, workspace string, req *CreateDeploymentSourceRequest) (DeploymentSourceRegistration, error) {
	for attempt := 0; ; attempt++ {
		var data DeploymentSourceRegistration
		err := c.post(ctx, "/v1/deployments/sources", req, &data, workspaceRequestOptions(workspace, ""))
		if !isStorageProvisioning(err) || attempt >= len(sourceProvisioningDelays) {
			return data, err
		}
		select {
		case <-ctx.Done():
			return DeploymentSourceRegistration{}, ctx.Err()
		case <-time.After(sourceProvisioningDelays[attempt]):
		}
	}
}

func isStorageProvisioning(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && apiErr.Action == sourceStorageProvisioning
}

func (c *Client) UploadDeploymentSource(ctx context.Context, upload *SourceUpload, body io.Reader, size int64) error {
	method := strings.ToUpper(strings.TrimSpace(upload.Method))
	if method == "" {
		method = http.MethodPut
	}
	if !secureStorageURL(upload.URL) {
		return errors.New("the API returned an upload address that is not https; refusing to upload")
	}
	req, err := http.NewRequestWithContext(ctx, method, upload.URL, body)
	if err != nil {
		return errors.New("the API returned an invalid upload address")
	}
	req.ContentLength = size
	for k, v := range upload.Headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Transport: sharedTransport}).Do(req) //nolint:gosec // G704: the upload URL is a presigned URL issued by the Rumpty API
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		rumptylog.Debug("source upload failed", "error", err)
		return errors.New("uploading the archive failed: could not reach the storage service; use --log-level=debug for details")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodyBytes))
		return fmt.Errorf("uploading the archive failed: storage answered %s", resp.Status)
	}
	return nil
}

func secureStorageURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http" && isLoopback(u.Hostname()))
}

func (c *Client) GetDeploymentSourceDownload(ctx context.Context, workspace, sourceUID string) (SourceDownload, error) {
	var data SourceDownload
	err := c.getWithOptions(ctx, "/v1/deployments/sources/"+url.PathEscape(sourceUID)+"/download", &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

func (c *Client) DownloadDeploymentSource(ctx context.Context, download *SourceDownload) (io.ReadCloser, error) {
	if !secureStorageURL(download.URL) {
		return nil, errors.New("the API returned a download address that is not https; refusing to download")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, download.URL, http.NoBody)
	if err != nil {
		return nil, errors.New("the API returned an invalid download address")
	}
	client := &http.Client{Transport: sharedTransport, CheckRedirect: func(next *http.Request, _ []*http.Request) error {
		if !secureStorageURL(next.URL.String()) {
			return errors.New("redirected to an address that is not https")
		}
		return nil
	}}
	resp, err := client.Do(req) //nolint:gosec // G704: the download URL is a presigned URL issued by the Rumpty API
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		rumptylog.Debug("source download failed", "error", err)
		return nil, errors.New("downloading the live source failed: could not reach the storage service; use --log-level=debug for details")
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodyBytes))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("downloading the live source failed: storage answered %s", resp.Status)
	}
	return resp.Body, nil
}

func (c *Client) CompleteDeploymentSource(ctx context.Context, workspace, sourceUID string) (DeploymentSource, error) {
	var data DeploymentSource
	err := c.post(ctx, "/v1/deployments/sources/"+url.PathEscape(sourceUID)+"/complete", struct{}{}, &data, workspaceRequestOptions(workspace, ""))
	var apiErr *Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		return data, fmt.Errorf("the uploaded archive was rejected (%s); run the deploy again", strings.TrimSuffix(apiErr.Message, "."))
	}
	return data, err
}

func (c *Client) CreateDeployment(ctx context.Context, workspace string, req *CreateDeploymentRequest, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, "/v1/deployments", req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) DeploySource(ctx context.Context, workspace, deploymentUID string, req DeploySourceRequest, idempotency string) (DeploymentOperation, error) {
	var data DeploymentOperation
	err := c.post(ctx, deploymentPath(deploymentUID, "deploy"), req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

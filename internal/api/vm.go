package api

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

const headerWorkspaceSlug = "X-Workspace-Slug"
const headerIdempotency = "X-Idempotency"

func workspaceRequestOptions(workspace, idempotency string) requestOptions {
	return requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
			headerIdempotency:   idempotency,
		},
	}
}

func (c *Client) ListVMs(ctx context.Context, workspace string) ([]VM, error) {
	var data []VM
	opts := requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
		},
	}
	if err := c.getWithOptions(ctx, "/v1/vms", &data, opts); err != nil {
		return nil, err
	}
	if data == nil {
		return []VM{}, nil
	}
	return data, nil
}

func (c *Client) ListVMApps(ctx context.Context, workspace, vmUID string) ([]VMApp, error) {
	var data []VMApp
	if err := c.getWithOptions(ctx, vmPath(vmUID, "apps"), &data, requestOptions{
		headers: map[string]string{
			headerWorkspaceSlug: workspace,
		},
	}); err != nil {
		return nil, err
	}
	if data == nil {
		return []VMApp{}, nil
	}
	return data, nil
}

// ListVMSnapshots returns a VM's snapshots, newest first.
func (c *Client) ListVMSnapshots(ctx context.Context, workspace, vmUID string) ([]VMSnapshot, error) {
	var data []VMSnapshot
	if err := c.getWithOptions(ctx, vmPath(vmUID, "snapshots"), &data, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	if data == nil {
		return []VMSnapshot{}, nil
	}
	return data, nil
}

func (c *Client) CreateVMSnapshot(ctx context.Context, workspace, vmUID, name, idempotency string) (VMOperationResult, error) {
	req := struct {
		Name string `json:"name"`
	}{Name: name}
	var data VMOperationResult
	err := c.post(ctx, vmPath(vmUID, "snapshots"), req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// DeleteVMSnapshot queues deletion of one of a VM's snapshots. It is
// asynchronous: poll the returned operation until it finishes.
func (c *Client) DeleteVMSnapshot(ctx context.Context, workspace, vmUID, snapshotUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	path := vmPath(vmUID, "snapshots") + "/" + url.PathEscape(snapshotUID)
	err := c.deleteWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) RestoreVMSnapshot(ctx context.Context, workspace, vmUID, snapshotUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	path := vmPath(vmUID, "snapshots") + "/" + url.PathEscape(snapshotUID) + "/restore"
	err := c.post(ctx, path, nil, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) CreateVM(ctx context.Context, workspace string, req *CreateVMRequest, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	err := c.post(ctx, "/v1/vms", req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func vmPath(vmUID, action string) string {
	path := "/v1/vms/" + url.PathEscape(vmUID)
	if action != "" {
		path += "/" + action
	}
	return path
}

func (c *Client) StartVM(ctx context.Context, workspace, vmUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	err := c.post(ctx, vmPath(vmUID, "start"), nil, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) StopVM(ctx context.Context, workspace, vmUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	err := c.post(ctx, vmPath(vmUID, "stop"), nil, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) RebootVM(ctx context.Context, workspace, vmUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	err := c.post(ctx, vmPath(vmUID, "reboot"), nil, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// ResizeVM queues moving a VM to another compute plan. A running VM restarts;
// a stopped one gets the new size on its next start. Billing switches to the
// new plan's rate straight away.
func (c *Client) ResizeVM(ctx context.Context, workspace, vmUID, planSlug, idempotency string) (VMOperationResult, error) {
	req := struct {
		PlanSlug string `json:"plan_slug"`
	}{PlanSlug: planSlug}
	var data VMOperationResult
	err := c.post(ctx, vmPath(vmUID, "resize"), req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) DeleteVM(ctx context.Context, workspace, vmUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	err := c.deleteWithOptions(ctx, vmPath(vmUID, ""), &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) ExposeVMApp(ctx context.Context, workspace, vmUID string, req ExposeVMAppRequest, idempotency string) (ExposeVMAppResult, error) {
	var data ExposeVMAppResult
	err := c.post(ctx, vmPath(vmUID, "apps"), req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

func (c *Client) UnexposeVMApp(ctx context.Context, workspace, vmUID, app string, idempotency string) (UnexposeVMAppResult, error) {
	var data UnexposeVMAppResult
	path := vmPath(vmUID, "apps") + "/" + url.PathEscape(app)
	err := c.deleteWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// NewIdempotencyKey returns a unique key for a single VM lifecycle request.
func NewIdempotencyKey() string {
	return fmt.Sprintf("rumpty-cli-%d", time.Now().UnixNano())
}

// VMDetail is one VM as GET /v1/vms/:uid returns it.
type VMDetail struct {
	VM
	DesiredStatus string       `json:"desired_status,omitempty"`
	Desktop       bool         `json:"desktop,omitempty"`
	PrivateIP     string       `json:"private_ip,omitempty"`
	GuestUsername string       `json:"guest_username,omitempty"`
	ExpiresAt     *string      `json:"expires_at,omitempty"`
	Usage         *VMDiskUsage `json:"usage,omitempty"`
	SSHKeys       []SSHKey     `json:"ssh_keys,omitempty"`
	CreatedAt     string       `json:"created_at,omitempty"`
}

// VMDiskUsage is the guest-reported usage of the VM's root filesystem.
type VMDiskUsage struct {
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	UsedPercent float64 `json:"used_percent"`
	SampledAt   string  `json:"sampled_at,omitempty"`
	Stale       bool    `json:"stale"`
}

func (c *Client) GetVM(ctx context.Context, workspace, vmUID string) (VMDetail, error) {
	var data VMDetail
	err := c.getWithOptions(ctx, vmPath(vmUID, ""), &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

type VMCurrentMetrics struct {
	VMUID             string   `json:"vm_uid"`
	Available         bool     `json:"available"`
	Stale             bool     `json:"stale"`
	CPUPercent        *float64 `json:"cpu_percent,omitempty"`
	MemoryPercent     *float64 `json:"memory_percent,omitempty"`
	DiskPercent       *float64 `json:"disk_percent,omitempty"`
	NetworkRXBytes    *int64   `json:"network_rx_bytes,omitempty"`
	NetworkTXBytes    *int64   `json:"network_tx_bytes,omitempty"`
	SampledAt         string   `json:"sampled_at"`
	UnavailableReason string   `json:"unavailable_reason,omitempty"`
}

func (c *Client) GetVMCurrentMetrics(ctx context.Context, workspace, vmUID string) (VMCurrentMetrics, error) {
	var data VMCurrentMetrics
	err := c.getWithOptions(ctx, vmPath(vmUID, "metrics/current"), &data, workspaceRequestOptions(workspace, ""))
	return data, err
}

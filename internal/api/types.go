package api

import "strings"

type CertRequest struct {
	VM        string `json:"vm"`
	Username  string `json:"username,omitempty"`
	PublicKey string `json:"public_key"`
}

type CertResponse struct {
	VMName      string `json:"vm_name"`
	VMSlug      string `json:"vm_slug"`
	Username    string `json:"username"`
	RouterUser  string `json:"router_user"`
	EdgeHost    string `json:"edge_host"`
	EdgePort    int    `json:"edge_port"`
	Certificate string `json:"certificate"`
	ExpiresAt   string `json:"expires_at"`

	HostCAPublicKeys []string `json:"host_ca_public_keys,omitempty"`
}

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"` //nolint:gosec // API field name from backend contract
}

type VerifyLoginOTPRequest struct {
	OTPSession string `json:"otp_session"`
	Code       string `json:"code"`
}

type ResendLoginOTPRequest struct {
	OTPSession string `json:"otp_session"`
}

type AuthResponse struct {
	User        User   `json:"user,omitempty"`
	Token       string `json:"token,omitempty"`
	RequiresOTP bool   `json:"requires_otp,omitempty"`
	OTPSession  string `json:"otp_session,omitempty"`
}

type User struct {
	UID      string `json:"uid"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Verified bool   `json:"verified"`
}

type OperationStatus string

const (
	OperationSucceeded OperationStatus = "succeeded"
	OperationFailed    OperationStatus = "failed"
)

func (s OperationStatus) Normalize() OperationStatus {
	return OperationStatus(strings.ToLower(strings.TrimSpace(string(s))))
}

func (s OperationStatus) Succeeded() bool { return s.Normalize() == OperationSucceeded }

func (s OperationStatus) Failed() bool { return s.Normalize() == OperationFailed }

func (s OperationStatus) Done() bool { return s.Succeeded() || s.Failed() }

type Operation struct {
	UID          string          `json:"uid"`
	ResourceType string          `json:"resource_type"`
	ResourceUID  string          `json:"resource_uid"`
	ResourceName string          `json:"resource_name"`
	Action       string          `json:"action"`
	Status       OperationStatus `json:"status"`
	StartedAt    string          `json:"started_at,omitempty"`
	FinishedAt   string          `json:"finished_at,omitempty"`
	CreatedAt    string          `json:"created_at"`
	EventsURL    string          `json:"events_url"`
}

type CreateVMRequest struct {
	Name       string   `json:"name"`
	PlanSlug   string   `json:"plan_slug"`
	ImageSlug  string   `json:"image_slug"`
	VPCSlug    string   `json:"vpc_slug"`
	ZoneSlug   string   `json:"zone_slug,omitempty"`
	SSHKeyUIDs []string `json:"ssh_key_uids"`
}

type VMOperationResult struct {
	OperationID string          `json:"operation_id"`
	VMUID       string          `json:"vm_uid"`
	Name        string          `json:"name"`
	Action      string          `json:"action"`
	Status      OperationStatus `json:"status"`
	EventsURL   string          `json:"events_url"`
	IsReplay    bool            `json:"is_replay"`
	IsCompleted bool            `json:"is_completed,omitempty"`
}

type ExposeVMAppRequest struct {
	Name     string `json:"name,omitempty"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitempty"` // "http" (default) or "grpc"
}

// VMSnapshot is one snapshot of a VM. Only an "available" snapshot can be
// restored or used to create a VM; ConsumedBytes is 0 until it is ready.
const SnapshotAvailable = "available"

type VMSnapshot struct {
	UID           string `json:"uid"`
	VMUID         string `json:"vm_uid"`
	SourceVMName  string `json:"source_vm_name"`
	Detached      bool   `json:"detached"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Status        string `json:"status"`
	ConsumedBytes uint64 `json:"consumed_bytes"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type VMApp struct {
	UID         string `json:"uid"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Status      string `json:"status"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Hostname    string `json:"hostname"`
	URL         string `json:"url"`
	LastFailure string `json:"last_failure,omitempty"`
	CreatedAt   string `json:"created_at"`
}

type ExposeVMAppResult struct {
	OperationID string `json:"operation_id"`
	VMUID       string `json:"vm_uid"`
	VMName      string `json:"vm_name"`
	App         VMApp  `json:"app"`
	Status      string `json:"status"`
	EventsURL   string `json:"events_url"`
	IsReplay    bool   `json:"is_replay"`
	IsCompleted bool   `json:"is_completed,omitempty"`
}

type UnexposeVMAppResult struct {
	OperationID string `json:"operation_id"`
	VMUID       string `json:"vm_uid"`
	VMName      string `json:"vm_name"`
	App         VMApp  `json:"app"`
	Status      string `json:"status"`
	EventsURL   string `json:"events_url"`
	IsReplay    bool   `json:"is_replay"`
	IsCompleted bool   `json:"is_completed,omitempty"`
}

const (
	VMStatusRunning  = "running"
	VMStatusStopped  = "stopped"
	VMStatusFailed   = "failed"
	VMStatusDeleting = "deleting"
	VMStatusDeleted  = "deleted"
)

type VM struct {
	UID           string `json:"uid"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	DisplayStatus string `json:"display_status"`
	PlanSlug      string `json:"plan_slug,omitempty"`
	VCPU          int    `json:"vcpu,omitempty"`
	MemoryMiB     int    `json:"memory_mib,omitempty"`
	ImageSlug     string `json:"image_slug,omitempty"`
	ImageName     string `json:"image_name,omitempty"`
	ZoneSlug      string `json:"zone_slug"`
	DiskGiB       int    `json:"disk_gib"`
	AppURL        string `json:"app_url,omitempty"`
	AppPort       int    `json:"app_port,omitempty"`
}

type Workspace struct {
	UID         string `json:"uid"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	IsDefault   bool   `json:"is_default"`
	CreatedAt   string `json:"created_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

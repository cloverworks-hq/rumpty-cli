package api

import "context"

// DatabasePlan is a size a managed database can run on.
type DatabasePlan struct {
	UID                string `json:"uid,omitempty"`
	Name               string `json:"name"`
	Slug               string `json:"slug"`
	Product            string `json:"product"`
	Engine             string `json:"engine,omitempty"`
	ZoneSlug           string `json:"zone_slug"`
	VCPU               int    `json:"vcpu"`
	CPURequestMillis   int    `json:"cpu_request_millis,omitempty"`
	CPULimitMillis     int    `json:"cpu_limit_millis,omitempty"`
	MemoryMiB          int    `json:"memory_mib"`
	IncludedDiskGiB    int    `json:"included_disk_gib"`
	IncludedEgressGiB  int    `json:"included_egress_gib,omitempty"`
	NetworkIngressMbit int    `json:"network_ingress_mbit,omitempty"`
	NetworkEgressMbit  int    `json:"network_egress_mbit,omitempty"`
	MonthlyPriceCents  int64  `json:"monthly_price_cents"`
	HourlyPriceCents   int64  `json:"hourly_price_cents"`
	HourlyPriceMicros  int64  `json:"hourly_price_micros"`
	Currency           string `json:"currency"`
	Available          bool   `json:"available"`
}

// ListDatabasePlans returns the database plans that are available, cheapest
// first. The endpoint is public.
func (c *Client) ListDatabasePlans(ctx context.Context) ([]DatabasePlan, error) {
	data := []DatabasePlan{}
	if err := c.get(ctx, "/v1/databases/plans", &data); err != nil {
		return nil, err
	}
	return data, nil
}

// DatabaseVersion is an engine version a database can be created with.
type DatabaseVersion struct {
	UID          string `json:"uid,omitempty"`
	Engine       string `json:"engine"`
	Version      string `json:"version"`
	Architecture string `json:"architecture,omitempty"`
	Available    bool   `json:"available"`
}

// ListDatabaseVersions returns the engine versions databases can be created
// with. The endpoint is public.
func (c *Client) ListDatabaseVersions(ctx context.Context) ([]DatabaseVersion, error) {
	data := []DatabaseVersion{}
	if err := c.get(ctx, "/v1/databases/versions", &data); err != nil {
		return nil, err
	}
	return data, nil
}

// ResizeDatabase queues moving a database to another plan of the same
// engine. The database restarts, and billing switches to the new plan's rate
// straight away.
func (c *Client) ResizeDatabase(ctx context.Context, workspace, uid, planSlug, idempotency string) (DatabaseOperationResult, error) {
	req := struct {
		PlanSlug string `json:"plan_slug"`
	}{PlanSlug: planSlug}
	var data DatabaseOperationResult
	err := c.post(ctx, dbPath(uid)+"/resize", req, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

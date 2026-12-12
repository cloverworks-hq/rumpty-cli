package api

import (
	"bytes"
	"context"
	"errors"
	"net/url"

	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
)

// InvoiceCompany describes the issuer of an invoice.
type InvoiceCompany struct {
	Name    string `json:"name"`
	TaxID   string `json:"tax_id,omitempty"`
	Address string `json:"address,omitempty"`
}

// InvoiceLine is one billed item on an invoice.
type InvoiceLine struct {
	Description  string  `json:"description"`
	ResourceType string  `json:"resource_type,omitempty"`
	Metric       string  `json:"metric,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Quantity     float64 `json:"quantity"`
	NetCents     int     `json:"net_cents"`
	TaxCents     int     `json:"tax_cents"`
	TaxRateBps   int     `json:"tax_rate_bps"`
	TaxType      string  `json:"tax_type"`
	TaxReason    string  `json:"tax_reason"`
}

// Invoice is a billing invoice with its line items.
type Invoice struct {
	UID              string         `json:"uid"`
	Number           string         `json:"number"`
	Status           string         `json:"status"`
	PeriodStart      string         `json:"period_start"`
	PeriodEnd        string         `json:"period_end"`
	IssuedAt         string         `json:"issued_at,omitempty"`
	PaidAt           string         `json:"paid_at,omitempty"`
	BaseCurrency     string         `json:"base_currency"`
	SubtotalNetCents int            `json:"subtotal_net_cents"`
	TaxTotalCents    int            `json:"tax_total_cents"`
	TotalGrossCents  int            `json:"total_gross_cents"`
	Currency         string         `json:"currency"`
	ExchangeRate     float64        `json:"exchange_rate"`
	SubtotalNetMinor int            `json:"subtotal_net_minor"`
	TaxTotalMinor    int            `json:"tax_total_minor"`
	TotalGrossMinor  int            `json:"total_gross_minor"`
	TaxType          string         `json:"tax_type"`
	TaxRateBps       int            `json:"tax_rate_bps"`
	TaxReason        string         `json:"tax_reason"`
	CustomerName     string         `json:"customer_name,omitempty"`
	CustomerEmail    string         `json:"customer_email,omitempty"`
	CustomerCountry  string         `json:"customer_country,omitempty"`
	CustomerTaxID    string         `json:"customer_tax_id,omitempty"`
	Company          InvoiceCompany `json:"company"`
	Lines            []InvoiceLine  `json:"lines"`
}

// ListInvoices returns the account's most recent invoices, newest first.
func (c *Client) ListInvoices(ctx context.Context) ([]Invoice, error) {
	var data []Invoice
	if err := c.get(ctx, "/v1/invoices", &data); err != nil {
		return nil, err
	}
	if data == nil {
		return []Invoice{}, nil
	}
	return data, nil
}

// DownloadInvoicePDF returns an invoice's PDF file. Errors come back as the
// usual JSON envelope; a success response that is not a PDF is an error.
func (c *Client) DownloadInvoicePDF(ctx context.Context, uid string) ([]byte, error) {
	if c.err != nil {
		return nil, c.err
	}
	path := "/v1/invoices/" + url.PathEscape(uid) + "/pdf"
	rumptylog.Debug("API request", "method", "GET", "path", path)
	resp, err := c.r.R().SetContext(ctx).Get(path)
	if err != nil {
		return nil, TransportError(err)
	}
	rumptylog.Debug("API response", "method", "GET", "path", path, "status", resp.StatusCode())
	body := resp.Body()
	if resp.IsError() {
		return nil, decodeEnvelope(resp, nil)
	}
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		if err := decodeEnvelope(resp, nil); err != nil {
			var apiErr *Error
			if errors.As(err, &apiErr) {
				return nil, err
			}
		}
		return nil, errors.New("the API did not return a PDF for this invoice")
	}
	return body, nil
}

// Wallet is the account's prepaid balance. The balance is held in USD;
// DisplayBalanceMinor is the same amount in DisplayCurrency, for display only.
type Wallet struct {
	BalanceCents        int     `json:"balance_cents"`
	Currency            string  `json:"currency"`
	DisplayCurrency     string  `json:"display_currency"`
	ExchangeRate        float64 `json:"exchange_rate"`
	DisplayBalanceMinor int     `json:"display_balance_minor"`
	PaymentsSandbox     bool    `json:"payments_sandbox,omitempty"`
}

// BillingCycle is the period a billing summary covers.
type BillingCycle struct {
	Mode     string `json:"mode"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

// BillingResourceShare is one resource's share of a breakdown group.
type BillingResourceShare struct {
	ResourceUID   string  `json:"resource_uid"`
	ResourceName  string  `json:"resource_name"`
	PlanSlug      string  `json:"plan_slug"`
	Quantity      float64 `json:"quantity"`
	AmountMicros  int64   `json:"amount_micros"`
	StillActive   bool    `json:"still_active"`
	LastPeriodEnd string  `json:"last_period_end"`
}

// BillingBreakdown groups this cycle's charges by resource type, metric and unit.
type BillingBreakdown struct {
	ResourceType     string                 `json:"resource_type"`
	Metric           string                 `json:"metric"`
	Unit             string                 `json:"unit"`
	Currency         string                 `json:"currency"`
	Quantity         float64                `json:"quantity"`
	AmountMicros     int64                  `json:"amount_micros"`
	AmountCents      int64                  `json:"amount_cents"`
	UsageRecordCount int                    `json:"usage_record_count"`
	ResourceCount    int                    `json:"resource_count"`
	Resources        []BillingResourceShare `json:"resources,omitempty"`
}

// FreeAllowance is the usage of one free tier.
type FreeAllowance struct {
	ResourceType string `json:"resource_type"`
	PlanSlug     string `json:"plan_slug"`
	PlanName     string `json:"plan_name"`
	Included     int64  `json:"included"`
	Used         int64  `json:"used"`
	Remaining    int64  `json:"remaining"`
}

// BillableResource is one resource that is billable right now.
type BillableResource struct {
	ResourceUID        string  `json:"resource_uid"`
	ResourceName       string  `json:"resource_name"`
	Status             string  `json:"status"`
	BillingStartedAt   string  `json:"billing_started_at"`
	HourlyAmountMicros int64   `json:"hourly_amount_micros"`
	MonthlyAmountCents int64   `json:"monthly_amount_cents"`
	FreeAllowance      bool    `json:"free_allowance"`
	CycleRuntimeHours  float64 `json:"cycle_runtime_hours"`
	CycleAmountMicros  int64   `json:"cycle_amount_micros"`
	StorageBytes       int64   `json:"storage_bytes,omitempty"`
}

// CurrentResources groups the resources billable right now by type and plan.
type CurrentResources struct {
	ResourceType       string             `json:"resource_type"`
	PlanSlug           string             `json:"plan_slug"`
	PlanName           string             `json:"plan_name"`
	Currency           string             `json:"currency"`
	ResourceCount      int                `json:"resource_count"`
	HourlyAmountMicros int64              `json:"hourly_amount_micros"`
	MonthlyAmountCents int64              `json:"monthly_amount_cents"`
	CycleRuntimeHours  float64            `json:"cycle_runtime_hours"`
	Resources          []BillableResource `json:"resources"`
}

// BillingSummary is the account's usage and charges for the current billing
// cycle, across every workspace it owns. Amounts in micros are millionths of
// Currency (USD).
type BillingSummary struct {
	Currency                  string             `json:"currency"`
	DisplayCurrency           string             `json:"display_currency"`
	ExchangeRate              float64            `json:"exchange_rate"`
	CurrentCycle              BillingCycle       `json:"current_cycle"`
	TotalAmountMicros         int64              `json:"total_amount_micros"`
	TotalAmountCents          int64              `json:"total_amount_cents"`
	CurrentHourlyAmountMicros int64              `json:"current_hourly_amount_micros"`
	CurrentMonthlyAmountCents int64              `json:"current_monthly_amount_cents"`
	CurrentResourceCount      int                `json:"current_resource_count"`
	UsageQuantity             float64            `json:"usage_quantity"`
	UsageRecordCount          int                `json:"usage_record_count"`
	ResourceCount             int                `json:"resource_count"`
	Breakdown                 []BillingBreakdown `json:"breakdown"`
	FreeAllowances            []FreeAllowance    `json:"free_allowances"`
	CurrentResources          []CurrentResources `json:"current_resources"`
}

// GetWallet returns the account's wallet balance.
func (c *Client) GetWallet(ctx context.Context) (Wallet, error) {
	var data Wallet
	err := c.get(ctx, "/v1/wallet", &data)
	return data, err
}

// GetBillingSummary returns the account's usage and charges for the current
// billing cycle.
func (c *Client) GetBillingSummary(ctx context.Context) (BillingSummary, error) {
	var data BillingSummary
	err := c.get(ctx, "/v1/billing/summary", &data)
	return data, err
}

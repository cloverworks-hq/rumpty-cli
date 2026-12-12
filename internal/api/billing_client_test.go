package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestClient_GetWallet(t *testing.T) {
	t.Parallel()

	var path string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		assert.Equal(t, http.MethodGet, r.Method)
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(
			`{"balance_cents":2480,"currency":"USD","display_currency":"NGN","exchange_rate":1500,"display_balance_minor":3720000}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetWallet(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/v1/wallet", path)
	assert.Equal(t, 2480, got.BalanceCents)
	assert.Equal(t, "NGN", got.DisplayCurrency)
	assert.Equal(t, 3720000, got.DisplayBalanceMinor)
}

func TestClient_GetBillingSummary(t *testing.T) {
	t.Parallel()

	payload := json.RawMessage(`{
		"currency": "USD", "display_currency": "USD", "exchange_rate": 1,
		"current_cycle": {"mode": "calendar_month", "starts_at": "2026-11-01T00:00:00Z", "ends_at": "2026-12-01T00:00:00Z"},
		"total_amount_micros": 5869200, "total_amount_cents": 587,
		"current_hourly_amount_micros": 13973, "current_monthly_amount_cents": 1020, "current_resource_count": 1,
		"breakdown": [{"resource_type": "vm", "metric": "runtime", "unit": "hour", "currency": "USD", "quantity": 420.04,
			"amount_micros": 5869200, "amount_cents": 587, "usage_record_count": 18, "resource_count": 1,
			"resources": [{"resource_uid": "r-1", "resource_name": "web-1", "plan_slug": "small", "quantity": 420.04, "amount_micros": 5869200, "still_active": true}]}],
		"free_allowances": [{"resource_type": "inference", "plan_slug": "inference-tokens", "plan_name": "AI inference tokens", "included": 1000000, "used": 15230, "remaining": 984770}],
		"current_resources": [{"resource_type": "vm", "plan_slug": "small", "plan_name": "Small", "currency": "USD", "resource_count": 1,
			"hourly_amount_micros": 13973, "monthly_amount_cents": 1020, "cycle_runtime_hours": 420.04,
			"resources": [{"resource_uid": "r-1", "resource_name": "web-1", "status": "running", "hourly_amount_micros": 13973}]}]
	}`)

	var path string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", payload))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetBillingSummary(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/v1/billing/summary", path)
	assert.Equal(t, "2026-12-01T00:00:00Z", got.CurrentCycle.EndsAt)
	assert.Equal(t, int64(5869200), got.TotalAmountMicros)
	assert.Equal(t, 1, got.CurrentResourceCount)
	require.Len(t, got.Breakdown, 1)
	assert.InDelta(t, 420.04, got.Breakdown[0].Quantity, 0.001)
	assert.Equal(t, "web-1", got.Breakdown[0].Resources[0].ResourceName)
	require.Len(t, got.FreeAllowances, 1)
	assert.Equal(t, int64(984770), got.FreeAllowances[0].Remaining)
	require.Len(t, got.CurrentResources, 1)
	assert.Equal(t, "running", got.CurrentResources[0].Resources[0].Status)
}

func TestClient_GetWallet_emailNotVerified(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusForbidden, apiEnvelope(false, "verify your email address", "verify_email", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").GetWallet(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "verify")
}

func TestClient_DownloadInvoicePDF(t *testing.T) {
	t.Parallel()

	pdf := []byte("%PDF-1.7\n%fake invoice\n")
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/invoices/inv-1/pdf", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="invoice-INV-2026-000123.pdf"`)
		_, _ = w.Write(pdf)
	}))

	got, err := api.NewClient(srv.URL, "tok").DownloadInvoicePDF(context.Background(), "inv-1")
	require.NoError(t, err)
	assert.Equal(t, pdf, got)
}

func TestClient_DownloadInvoicePDF_escapesUID(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/invoices/..%2Fwallet/pdf", r.URL.EscapedPath())
		_, _ = w.Write([]byte("%PDF-1.7\n"))
	}))

	_, err := api.NewClient(srv.URL, "tok").DownloadInvoicePDF(context.Background(), "../wallet")
	require.NoError(t, err)
}

func TestClient_DownloadInvoicePDF_errorShowsServerMessage(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusForbidden, apiEnvelope(false, "verify your email before using this feature", "verify_email", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").DownloadInvoicePDF(context.Background(), "inv-1")
	var apiErr *api.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	assert.Equal(t, "verify_email", apiErr.Action)
	assert.Contains(t, err.Error(), "verify your email")
}

func TestClient_DownloadInvoicePDF_rejectsNonPDF(t *testing.T) {
	t.Parallel()

	for name, handler := range map[string]http.HandlerFunc{
		"html page": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<html>maintenance</html>"))
		},
		"json success": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", map[string]any{"uid": "inv-1"}))
		},
		"empty body": func(w http.ResponseWriter, _ *http.Request) {},
	} {
		srv := newTestServer(t, handler)
		_, err := api.NewClient(srv.URL, "tok").DownloadInvoicePDF(context.Background(), "inv-1")
		require.EqualError(t, err, "the API did not return a PDF for this invoice", name)
	}
}

func TestClient_DownloadInvoicePDF_okStatusWithFailedEnvelope(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, apiEnvelope(false, "invoice not ready", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").DownloadInvoicePDF(context.Background(), "inv-1")
	require.EqualError(t, err, "invoice not ready")
}

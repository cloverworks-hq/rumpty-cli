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

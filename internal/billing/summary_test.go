package billing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/billing"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func newShowRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func testWallet() api.Wallet {
	return api.Wallet{BalanceCents: 2480, Currency: "USD", DisplayCurrency: "USD", ExchangeRate: 1, DisplayBalanceMinor: 2480}
}

func testSummary() api.BillingSummary {
	return api.BillingSummary{
		Currency: "USD", DisplayCurrency: "USD", ExchangeRate: 1,
		CurrentCycle:              api.BillingCycle{Mode: "calendar_month", StartsAt: "2026-11-01T00:00:00Z", EndsAt: "2026-12-01T00:00:00Z"},
		TotalAmountMicros:         5869200,
		TotalAmountCents:          587,
		CurrentHourlyAmountMicros: 13973,
		CurrentMonthlyAmountCents: 1020,
		CurrentResourceCount:      1,
		Breakdown: []api.BillingBreakdown{
			{ResourceType: "vm", Metric: "runtime", Unit: "hour", Quantity: 420.04, AmountMicros: 5869200, AmountCents: 587},
		},
		CurrentResources: []api.CurrentResources{
			{ResourceType: "vm", PlanSlug: "small", PlanName: "Small", ResourceCount: 1, HourlyAmountMicros: 13973, MonthlyAmountCents: 1020},
		},
		FreeAllowances: []api.FreeAllowance{
			{ResourceType: "inference", PlanSlug: "inference-tokens", PlanName: "AI inference tokens", Included: 1000000, Used: 15230, Remaining: 984770},
		},
	}
}

func TestShow_printsBalanceCycleAndUsage(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(testWallet(), nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(testSummary(), nil)
	rt, out := newShowRuntime(mock)

	require.NoError(t, billing.Show(context.Background(), rt, term.OutputTable))
	s := out.String()
	for _, want := range []string{
		"Balance:        USD 24.80",
		"Billing cycle:  Nov 1 to Dec 1",
		"Charges so far: USD 5.87",
		"Current rate:   USD 0.0140/hour, USD 10.20/month (1 resource)",
		"BILLABLE NOW", "Small", "USD 0.0140", "USD 10.20",
		"THIS CYCLE", "VM", "runtime", "420.04 hours",
		"FREE ALLOWANCE", "AI inference", "AI inference tokens", "15,230", "1,000,000", "984,770",
	} {
		assert.Contains(t, s, want)
	}
}

func TestShow_showsDisplayCurrency(t *testing.T) {
	wallet := api.Wallet{BalanceCents: 2480, Currency: "USD", DisplayCurrency: "NGN", ExchangeRate: 1500, DisplayBalanceMinor: 3720000}
	summary := testSummary()
	summary.DisplayCurrency, summary.ExchangeRate = "NGN", 1500
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(wallet, nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(summary, nil)
	rt, out := newShowRuntime(mock)

	require.NoError(t, billing.Show(context.Background(), rt, term.OutputTable))
	assert.Contains(t, out.String(), "Balance:        NGN 37,200.00")
	assert.Contains(t, out.String(), "Charges so far: NGN 8,803.80")
}

func TestShow_nothingBillable(t *testing.T) {
	summary := api.BillingSummary{Currency: "USD", DisplayCurrency: "USD", ExchangeRate: 1,
		CurrentCycle: api.BillingCycle{StartsAt: "2026-12-01T00:00:00Z", EndsAt: "2027-01-01T00:00:00Z"}}
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(api.Wallet{DisplayCurrency: "USD"}, nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(summary, nil)
	rt, out := newShowRuntime(mock)

	require.NoError(t, billing.Show(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "Balance:        USD 0.00")
	assert.Contains(t, s, "Charges so far: USD 0.00")
	assert.Contains(t, s, "nothing billable right now")
	assert.NotContains(t, s, "BILLABLE NOW")
	assert.NotContains(t, s, "THIS CYCLE")
	assert.NotContains(t, s, "FREE ALLOWANCE")
}

func TestShow_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(testWallet(), nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(testSummary(), nil)
	rt, out := newShowRuntime(mock)

	require.NoError(t, billing.Show(context.Background(), rt, term.OutputJSON))
	var got struct {
		Wallet  map[string]any `json:"wallet"`
		Summary map[string]any `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.EqualValues(t, 2480, got.Wallet["balance_cents"])
	assert.EqualValues(t, 5869200, got.Summary["total_amount_micros"])
	assert.Len(t, got.Summary["breakdown"], 1)
}

func TestShow_walletError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(api.Wallet{}, errors.New("verify your email"))
	rt, _ := newShowRuntime(mock)

	err := billing.Show(context.Background(), rt, term.OutputTable)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "verify your email")
}

func TestShow_summaryError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(testWallet(), nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(api.BillingSummary{}, errors.New("boom"))
	rt, out := newShowRuntime(mock)

	require.Error(t, billing.Show(context.Background(), rt, term.OutputTable))
	assert.Empty(t, out.String())
}

func TestShow_smallUsageKeepsPrecision(t *testing.T) {
	summary := testSummary()
	summary.Breakdown = []api.BillingBreakdown{{ResourceType: "volume", Metric: "storage", Unit: "gb_month", Quantity: 0.0005632112823416964, AmountMicros: 40}}
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().GetWallet(gomock.Any()).Return(testWallet(), nil)
	mock.EXPECT().GetBillingSummary(gomock.Any()).Return(summary, nil)
	rt, out := newShowRuntime(mock)

	require.NoError(t, billing.Show(context.Background(), rt, term.OutputTable))
	assert.Contains(t, out.String(), "0.0006 GB-month")
}

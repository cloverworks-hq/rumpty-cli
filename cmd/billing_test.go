package commands

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runBilling(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out, errOut bytes.Buffer
	rt.Streams.Out = &out
	rt.Streams.ErrOut = &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "billing"}, args...))
	err := root.Execute()
	return out.String(), err
}

func expectBilling(m *mocks.MockClientAPIMockRecorder) {
	m.GetWallet(gomock.Any()).Return(api.Wallet{DisplayCurrency: "USD", ExchangeRate: 1, DisplayBalanceMinor: 2480}, nil)
	m.GetBillingSummary(gomock.Any()).Return(api.BillingSummary{
		DisplayCurrency: "USD", ExchangeRate: 1,
		CurrentCycle: api.BillingCycle{StartsAt: "2026-11-01T00:00:00Z", EndsAt: "2026-12-01T00:00:00Z"},
	}, nil)
}

func TestBilling_showsBalance(t *testing.T) {
	out, err := runBilling(t, expectBilling)
	require.NoError(t, err)
	assert.Contains(t, out, "Balance:")
	assert.Contains(t, out, "USD 24.80")
}

func TestBilling_json(t *testing.T) {
	out, err := runBilling(t, expectBilling, "-o", "json")
	require.NoError(t, err)
	assert.Contains(t, out, `"wallet"`)
	assert.Contains(t, out, `"summary"`)
}

func TestBilling_badOutputFormat(t *testing.T) {
	_, err := runBilling(t, nil, "-o", "yaml")
	require.Error(t, err)
}

func TestBilling_unknownSubcommand(t *testing.T) {
	_, err := runBilling(t, nil, "nope")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown command "nope"`)
}

func TestBilling_invoicesStillWorks(t *testing.T) {
	out, err := runBilling(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListInvoices(gomock.Any()).Return([]api.Invoice{}, nil)
	}, "invoices")
	require.NoError(t, err)
	assert.Contains(t, out, "No invoices yet.")
}

func TestBillingInvoicesDownload_savesPDF(t *testing.T) {
	t.Chdir(t.TempDir())
	out, err := runBilling(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListInvoices(gomock.Any()).Return([]api.Invoice{{UID: "inv-1", Number: "INV-2026-000123"}}, nil)
		m.DownloadInvoicePDF(gomock.Any(), "inv-1").Return([]byte("%PDF-1.7\n"), nil)
	}, "invoices", "download", "INV-2026-000123", "--output", "october.pdf")
	require.NoError(t, err)
	assert.Contains(t, out, "Saved invoice INV-2026-000123 to october.pdf")
	assert.FileExists(t, "october.pdf")
}

func TestBillingInvoicesDownload_needsOneInvoice(t *testing.T) {
	_, err := runBilling(t, nil, "invoices", "download")
	require.ErrorContains(t, err, "missing invoice number")
	assert.True(t, config.IsUsageError(err))

	_, err = runBilling(t, nil, "invoices", "download", "a", "b")
	require.ErrorContains(t, err, `unexpected argument "b"`)
}

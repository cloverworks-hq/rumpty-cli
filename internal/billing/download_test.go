package billing_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

var testPDF = []byte("%PDF-1.7\n%invoice\n")

func downloadRuntime(t *testing.T) (*app.Runtime, *mocks.MockClientAPI, *bytes.Buffer) {
	t.Helper()
	t.Chdir(t.TempDir())
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, mock, out
}

func listed() []api.Invoice {
	return []api.Invoice{
		{UID: "inv-2", Number: "INV-2026-000124"},
		{UID: "inv-1", Number: "INV-2026-000123"},
	}
}

func TestDownloadInvoice_byNumberToDefaultFile(t *testing.T) {
	rt, mock, out := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "inv-2026-000123", "", false))

	got, err := os.ReadFile("invoice-INV-2026-000123.pdf")
	require.NoError(t, err)
	assert.Equal(t, testPDF, got)
	assert.Contains(t, out.String(), "Saved invoice INV-2026-000123 to invoice-INV-2026-000123.pdf")
}

func TestDownloadInvoice_byUID(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-2").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "inv-2", "", false))
	assert.FileExists(t, "invoice-INV-2026-000124.pdf")
}

func TestDownloadInvoice_unlistedRefIsTriedAsUID(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "old-uid").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "old-uid", "", false))
	assert.FileExists(t, "invoice-old-uid.pdf")
}

func TestDownloadInvoice_unknownInvoice(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "INV-1999").
		Return(nil, &api.Error{StatusCode: http.StatusNotFound, Message: "invoice not found"})

	err := billing.DownloadInvoice(context.Background(), rt, "INV-1999", "", false)
	require.EqualError(t, err, "no invoice \"INV-1999\" among your 2 most recent; run `rumpty billing invoices` to see them, or pass the UID of an older invoice")
	assert.NoFileExists(t, "invoice-INV-1999.pdf")
}

func TestDownloadInvoice_refusesToOverwriteWithoutForce(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	require.NoError(t, os.WriteFile("invoice-INV-2026-000123.pdf", []byte("keep me"), 0o600))
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)

	err := billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "", false)
	require.ErrorContains(t, err, "invoice-INV-2026-000123.pdf already exists; pass --force to replace it")

	got, err := os.ReadFile("invoice-INV-2026-000123.pdf")
	require.NoError(t, err)
	assert.Equal(t, "keep me", string(got))
}

func TestDownloadInvoice_forceReplaces(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	require.NoError(t, os.WriteFile("october.pdf", []byte("old"), 0o600))
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "october.pdf", true))
	got, err := os.ReadFile("october.pdf")
	require.NoError(t, err)
	assert.Equal(t, testPDF, got)
}

func TestDownloadInvoice_outputFolder(t *testing.T) {
	for name, output := range map[string]string{"existing folder": "existing", "trailing slash": "new" + string(filepath.Separator)} {
		t.Run(name, func(t *testing.T) {
			rt, mock, _ := downloadRuntime(t)
			require.NoError(t, os.Mkdir("existing", 0o750))
			mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
			mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").Return(testPDF, nil)

			require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", output, false))
			assert.FileExists(t, filepath.Join(output, "invoice-INV-2026-000123.pdf"))
		})
	}
}

func TestDownloadInvoice_unsafeNumberStaysInFolder(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return([]api.Invoice{{UID: "inv-x", Number: `../..\evil`}}, nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-x").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "inv-x", "", false))
	assert.FileExists(t, "invoice-..-..-evil.pdf")
}

func TestDownloadInvoice_downloadErrorWritesNothing(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").
		Return(nil, &api.Error{StatusCode: http.StatusForbidden, Message: "verify your email before using this feature"})

	err := billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "", false)
	require.EqualError(t, err, "download invoice INV-2026-000123: verify your email before using this feature")
	entries, readErr := os.ReadDir(".")
	require.NoError(t, readErr)
	assert.Empty(t, entries)
}

func TestDownloadInvoice_listErrorStops(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(nil, assert.AnError)

	require.ErrorIs(t, billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "", false), assert.AnError)
}

func TestDownloadInvoice_notFoundForListedInvoiceKeepsServerError(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").
		Return(nil, &api.Error{StatusCode: http.StatusNotFound, Message: "invoice not found"})

	err := billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "", false)
	require.EqualError(t, err, "download invoice INV-2026-000123: invoice not found")
}

func TestDownloadInvoice_rejectsOutputFormatAsPath(t *testing.T) {
	rt, _, _ := downloadRuntime(t)

	err := billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", "json", false)
	require.ErrorContains(t, err, "not an output format")
	assert.True(t, config.IsUsageError(err))
}

func TestDownloadInvoice_outputInNewFolder(t *testing.T) {
	rt, mock, _ := downloadRuntime(t)
	mock.EXPECT().ListInvoices(gomock.Any()).Return(listed(), nil)
	mock.EXPECT().DownloadInvoicePDF(gomock.Any(), "inv-1").Return(testPDF, nil)

	require.NoError(t, billing.DownloadInvoice(context.Background(), rt, "INV-2026-000123", filepath.Join("invoices", "oct.pdf"), false))
	assert.FileExists(t, filepath.Join("invoices", "oct.pdf"))
}

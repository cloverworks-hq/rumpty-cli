package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// DownloadInvoice saves an invoice's PDF. ref is an invoice number as shown by
// `rumpty billing invoices`, or an invoice UID. Without output the file is
// invoice-<number>.pdf in the current directory; when output is a folder the
// file goes in it under that name. An existing file is only replaced when
// force is set.
func DownloadInvoice(ctx context.Context, rt *app.Runtime, ref, output string, force bool) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return config.NewUsageError("missing invoice number; run `rumpty billing invoices` to see them")
	}
	if o := strings.ToLower(strings.TrimSpace(output)); o == "json" || o == "table" {
		return config.NewUsageError("--output is where to save the PDF here, not an output format; give a file name such as invoice.pdf")
	}
	w := rt.ErrOut()

	spin := term.StartLoading(w, "Finding invoice "+ref)
	invoices, err := rt.API().ListInvoices(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	uid, name, listed := ref, ref, false
	for i := range invoices {
		inv := &invoices[i]
		if inv.UID == ref || strings.EqualFold(inv.Number, ref) {
			uid, listed = inv.UID, true
			if inv.Number != "" {
				name = inv.Number
			}
			break
		}
	}

	path := invoicePath(output, name)
	if !force {
		if err := refuseExisting(path); err != nil {
			return err
		}
	}

	spin = term.StartLoading(w, "Downloading invoice "+name)
	pdf, err := rt.API().DownloadInvoicePDF(ctx, uid)
	spin.Stop()
	if err != nil {
		var apiErr *api.Error
		if !listed && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return fmt.Errorf("no invoice %q among your %d most recent; run `rumpty billing invoices` to see them, or pass the UID of an older invoice", ref, len(invoices))
		}
		return fmt.Errorf("download invoice %s: %w", name, err)
	}
	if err := writeFile(path, pdf, force); err != nil {
		return err
	}

	out := rt.Streams.Out
	fmt.Fprintln(out, term.Success(out, fmt.Sprintf("Saved invoice %s to %s (%s)", name, path, term.Bytes(int64(len(pdf))))))
	return nil
}

// invoicePath returns the file to write: output itself, or
// invoice-<name>.pdf inside output when it is a folder (one that exists, or
// one named with a trailing slash), or in the current directory without it.
func invoicePath(output, name string) string {
	file := "invoice-" + safeFileName(name) + ".pdf"
	output = strings.TrimSpace(output)
	if output == "" {
		return file
	}
	info, err := os.Stat(output)
	if (err == nil && info.IsDir()) || strings.HasSuffix(output, "/") || strings.HasSuffix(output, string(filepath.Separator)) {
		return filepath.Join(output, file)
	}
	return output
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '-'
		}
	}, s)
}

func refuseExisting(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; pass --force to replace it, or --output to write somewhere else", path)
	}
	return nil
}

// writeFile writes to a temporary file in the same folder and renames it into
// place, so an interrupted download never leaves a partial PDF behind.
func writeFile(path string, content []byte, force bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if !force {
		if err := refuseExisting(path); err != nil {
			return err
		}
	}
	////nolint:gosec // G703: the output path is caller-supplied by design; the file is written to a temp file in its own directory and renamed
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

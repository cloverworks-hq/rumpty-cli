package buckets

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// List prints the workspace's buckets
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.Streams.ErrOut, "Loading buckets in "+workspace)
	buckets, err := rt.API().ListAssetBuckets(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, buckets)
	}
	if len(buckets) == 0 {
		fmt.Fprintf(w, "No buckets in %s.\n", workspace)
		return nil
	}

	table := term.NewTable(w, "NAME", "STATUS", "VISIBILITY", "USED")
	for i := range buckets {
		table.Row(
			term.Bold(w, buckets[i].Slug),
			term.StatusBadge(w, (buckets[i].Status)),
			buckets[i].Visibility,
			formatBytes(buckets[i].StorageUsedBytes),
		)
	}
	if err := table.Render(); err != nil {
		return err
	}

	summary := []string{plural(len(buckets), "bucket", "buckets")}
	term.Summary(w, summary...)
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

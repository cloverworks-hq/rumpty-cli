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
			term.Bytes(buckets[i].StorageUsedBytes),
		)
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(buckets), "bucket", "buckets"))
	return nil
}

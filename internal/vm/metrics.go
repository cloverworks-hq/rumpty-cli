package vm

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func Metrics(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading metrics for "+strings.TrimSpace(ref))
	defer spin.Stop()
	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	sample, err := rt.API().GetVMCurrentMetrics(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("get metrics for %s: %w", target.Slug, err)
	}
	spin.Stop()

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, sample)
	}
	if !sample.Available {
		message := "Metrics unavailable for " + target.Slug
		if reason := strings.TrimSpace(sample.UnavailableReason); reason != "" {
			message += " (" + reason + ")"
		}
		_, err := fmt.Fprintln(w, message+".")
		return err
	}

	table := term.NewTable(w, "METRIC", "VALUE")
	table.Row("VM", term.Bold(w, target.Slug))
	table.Row("Sampled at", orDash(sample.SampledAt))
	if sample.Stale {
		table.Row("Sample status", "stale")
	}
	table.Row("CPU", metricPercent(sample.CPUPercent))
	table.Row("Memory", metricPercent(sample.MemoryPercent))
	table.Row("Root disk", metricPercent(sample.DiskPercent))
	table.Row("Network received", metricBytes(sample.NetworkRXBytes))
	table.Row("Network sent", metricBytes(sample.NetworkTXBytes))
	return table.Render()
}

func metricPercent(value *float64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *value)
}

func metricBytes(value *int64) string {
	if value == nil {
		return "—"
	}
	bytes := *value
	if bytes >= 1<<20 {
		return formatBytes(uint64(bytes))
	}
	if bytes >= 1<<10 {
		return fmt.Sprintf("%.1fKiB", float64(bytes)/(1<<10))
	}
	return fmt.Sprintf("%d B", bytes)
}

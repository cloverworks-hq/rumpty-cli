// Package ops shows a workspace's operations: VM starts, deletes, domain
// changes and other work that runs in the background.
package ops

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// List prints the workspace's most recent operations, newest first.
func List(ctx context.Context, rt *app.Runtime, limit int, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartLoading(rt.ErrOut(), "Loading operations in "+workspace)
	operations, err := rt.API().ListOperations(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}
	total := len(operations)
	if limit > 0 && total > limit {
		operations = operations[:limit]
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, operations)
	}
	if total == 0 {
		fmt.Fprintf(w, "No operations in %s.\n", workspace)
		return nil
	}
	table := term.NewTable(w, "ID", "ACTION", "RESOURCE", "STATUS", "CREATED")
	for i := range operations {
		op := &operations[i]
		table.Row(op.UID, op.Action, resource(op), term.StatusBadge(w, string(op.Status)), ago(op.CreatedAt, time.Now()))
	}
	if err := table.Render(); err != nil {
		return err
	}
	summary := term.Plural(len(operations), "operation", "operations")
	if total > len(operations) {
		summary = fmt.Sprintf("%d of %d operations; use --limit to see more", len(operations), total)
	}
	term.Summary(w, summary)
	return nil
}

// Get prints one operation.
func Get(ctx context.Context, rt *app.Runtime, id string, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartLoading(rt.ErrOut(), "Loading operation "+strings.TrimSpace(id))
	op, err := rt.API().GetOperation(ctx, workspace, strings.TrimSpace(id))
	spin.Stop()
	if err != nil {
		return err
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, op)
	}
	now := time.Now()
	field := func(label, value string) { fmt.Fprintf(w, "%-10s%s\n", label+":", value) }
	field("ID", op.UID)
	field("Action", op.Action)
	field("Resource", resource(&op))
	field("Status", term.StatusBadge(w, string(op.Status)))
	field("Created", ago(op.CreatedAt, now))
	if op.StartedAt != "" {
		field("Started", ago(op.StartedAt, now))
	}
	if op.FinishedAt != "" {
		field("Finished", ago(op.FinishedAt, now))
		if d, ok := between(op.StartedAt, op.FinishedAt); ok {
			field("Took", term.Elapsed(d))
		}
	}
	return nil
}

func resource(op *api.Operation) string {
	name := op.ResourceName
	if name == "" {
		name = op.ResourceUID
	}
	if op.ResourceType == "" {
		return orDash(name)
	}
	return strings.TrimSpace(op.ResourceType + " " + name)
}

// ago turns an RFC 3339 time into "5m ago"; unparsable times come back as is.
func ago(ts string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return orDash(ts)
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func between(start, end string) (time.Duration, bool) {
	s, err1 := time.Parse(time.RFC3339, start)
	e, err2 := time.Parse(time.RFC3339, end)
	if err1 != nil || err2 != nil || e.Before(s) {
		return 0, false
	}
	return e.Sub(s), true
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// Package audit shows the account's audit log.
package audit

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// MaxLimit is the most entries the API returns in one request.
const MaxLimit = 200

// Options filters the entries Ls shows.
type Options struct {
	Action       string
	ResourceType string
	// From and To are RFC 3339 times, or dates (see ParseTime).
	From  string
	To    string
	Limit int
	// Trail shows every member's entries in the current workspace instead of
	// only your own.
	Trail bool
}

// ParseTime reads a --from or --to value: an RFC 3339 time, or a date in UTC.
// A date given as the end of a range means the end of that day. It returns
// the time as RFC 3339, or "" for an empty value.
func ParseTime(flag, value string, endOfDay bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.UTC().Format(time.RFC3339), nil
	}
	if d, err := time.Parse(time.DateOnly, value); err == nil {
		if endOfDay {
			d = d.Add(24*time.Hour - time.Second)
		}
		return d.Format(time.RFC3339), nil
	}
	return "", fmt.Errorf("%s must be a date like 2026-12-01 or a time like 2026-12-01T09:30:00Z", flag)
}

// Ls prints audit log entries, newest first.
func Ls(ctx context.Context, rt *app.Runtime, opts *Options, format term.OutputFormat) error {
	if opts.Limit < 1 || opts.Limit > MaxLimit {
		return config.NewUsageError("--limit must be between 1 and %d", MaxLimit)
	}
	from, err := ParseTime("--from", opts.From, false)
	if err != nil {
		return config.NewUsageError("%v", err)
	}
	to, err := ParseTime("--to", opts.To, true)
	if err != nil {
		return config.NewUsageError("%v", err)
	}
	if from != "" && to != "" && from > to {
		return config.NewUsageError("--from must not be after --to")
	}

	query := &api.AuditLogQuery{
		Action:       strings.TrimSpace(opts.Action),
		ResourceType: strings.TrimSpace(opts.ResourceType),
		From:         from,
		To:           to,
		PageSize:     opts.Limit,
	}
	if opts.Trail {
		query.WorkspaceSlug = strings.TrimSpace(rt.Config.Workspace)
	}

	spin := term.StartLoading(rt.ErrOut(), "Loading audit log")
	entries, err := rt.API().ListAuditLogs(ctx, query)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, entries)
	}
	if len(entries) == 0 {
		fmt.Fprintln(w, term.Muted(w, "No audit log entries found."))
		return nil
	}

	table := term.NewTable(w, "TIME", "ACTOR", "ACTION", "RESOURCE", "STATUS", "IP")
	for i := range entries {
		e := &entries[i]
		table.Row(formatTime(e.CreatedAt), e.Actor, e.Action, resourceText(e), statusText(w, e), e.IPAddress)
	}
	if err := table.Render(); err != nil {
		return err
	}
	summary := []string{term.Plural(len(entries), "entry", "entries")}
	if len(entries) == opts.Limit {
		summary = append(summary, "newest first; use --limit to see more")
	}
	term.Summary(w, summary...)
	return nil
}

func formatTime(value string) string {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return value
	}
	return t.Local().Format("2006-01-02 15:04")
}

// resourceText names what an action touched, such as "vm web-1". The API
// sends an em dash when there is no resource.
func resourceText(e *api.AuditLogEntry) string {
	name := strings.TrimSpace(e.ResourceName)
	if name == "\u2014" {
		name = ""
	}
	switch {
	case e.ResourceType != "" && name != "":
		return e.ResourceType + " " + name
	case e.ResourceType != "":
		return e.ResourceType
	case name != "":
		return name
	}
	return "-"
}

func statusText(w io.Writer, e *api.AuditLogEntry) string {
	if e.Status == "successful" {
		return term.StatusBadge(w, "succeeded")
	}
	return term.StatusBadge(w, e.Status)
}

// Package audit shows the account's audit log.
package audit

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// MaxLimit is the most entries the API returns in one request.
const MaxLimit = 200

const DefaultLimit = 20

// Options filters the entries Ls shows.
type Options struct {
	Action       string
	ResourceType string
	// From and To are RFC 3339 times, or dates (see ParseTime).
	From  string
	To    string
	Limit int
	Page  int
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
	if opts.Page < 1 {
		return config.NewUsageError("--page must be 1 or more")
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
		Page:         opts.Page,
		PageSize:     opts.Limit,
	}
	if opts.Trail {
		query.WorkspaceSlug = strings.TrimSpace(rt.Config.Workspace)
	}

	spin := term.StartLoading(rt.ErrOut(), "Loading audit log")
	entries, page, err := rt.API().ListAuditLogs(ctx, query)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, entries)
	}
	if len(entries) == 0 {
		msg := "No audit log entries found."
		if page != nil && page.Total > 0 {
			msg = fmt.Sprintf("No audit log entries on page %d; there are %d in all.", page.Page, page.Total)
		}
		fmt.Fprintln(w, term.Muted(w, msg))
		return nil
	}

	zone := headerZone(entries)
	table := term.NewTable(w, "TIME ("+zone+")", "ACTOR", "ACTION", "RESOURCE", "STATUS", "VIA", "DETAILS", "UID")
	for i := range entries {
		e := &entries[i]
		table.Row(rowTime(e.CreatedAt, zone), e.Actor, actionText(e.Action),
			truncate(resourceText(e), maxResourceWidth), statusText(w, e), Via(e),
			truncate(Details(e), maxDetailsWidth), e.UID)
	}
	if err := table.Render(); err != nil {
		return err
	}
	if page != nil {
		first := (page.Page-1)*page.PageSize + 1
		last := min(first+len(entries)-1, page.Total)
		if first <= last && (first > 1 || last < page.Total) {
			errOut := rt.ErrOut()
			line := fmt.Sprintf("Showing %d\u2013%d of %d.", first, last, page.Total)
			if last < page.Total {
				line += " Next: " + nextCommand(opts, rt.Config.Workspace, page.Page+1, page.PageSize)
			}
			fmt.Fprintf(errOut, "\n%s\n", term.Muted(errOut, line))
			return nil
		}
	}
	summary := []string{term.Plural(len(entries), "entry", "entries")}
	if page == nil && len(entries) == opts.Limit {
		summary = append(summary, "newest first; use --limit to see more")
	}
	term.Summary(w, summary...)
	return nil
}

func nextCommand(opts *Options, workspace string, page, pageSize int) string {
	args := []string{"rumpty", "audit", "ls", "--page", strconv.Itoa(page)}
	add := func(flag, value string) {
		if value = strings.TrimSpace(value); value != "" {
			args = append(args, flag, shellArg(value))
		}
	}
	add("--action", opts.Action)
	add("--resource-type", opts.ResourceType)
	add("--from", opts.From)
	add("--to", opts.To)
	if pageSize != DefaultLimit {
		args = append(args, "--limit", strconv.Itoa(pageSize))
	}
	if opts.Trail {
		args = append(args, "--trail")
		add("--ws", workspace)
	}
	return strings.Join(args, " ")
}

func shellArg(s string) string {
	if !strings.ContainsAny(s, " \t\n'\"$`\\|&;<>()*?![]{}~#") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

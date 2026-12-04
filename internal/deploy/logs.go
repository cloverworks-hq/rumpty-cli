package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// minRunPrefix is the shortest run id prefix accepted for --run.
const minRunPrefix = 8

// Logs prints the build and deploy log of a deployment's latest run, or of
// the run given by runRef (a run uid or a prefix of one).
func Logs(ctx context.Context, rt *app.Runtime, ref, runRef string, format term.OutputFormat) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Loading logs for "+strings.TrimSpace(ref))
	defer spin.Stop()

	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	runs, err := rt.API().ListDeploymentRuns(ctx, workspace, deployment.UID)
	if err != nil {
		return err
	}
	run, err := pickRun(runs, runRef, deployment.Slug)
	if err != nil {
		return err
	}
	lines, err := rt.API().ListDeploymentRunLogs(ctx, workspace, deployment.UID, run.UID)
	if err != nil {
		return err
	}
	spin.Stop()

	out := rt.Streams.Out
	if format == term.OutputJSON {
		if err := term.WriteJSON(out, lines); err != nil {
			return err
		}
		return runResult(&run)
	}
	fmt.Fprintln(w, term.Muted(w, runSummary(&run)))
	if len(lines) == 0 {
		fmt.Fprintln(w, term.Muted(w, "No log lines for this run. Build logs are kept for 30 days."))
	}
	for i := range lines {
		fmt.Fprintln(out, formatLogLine(out, &lines[i]))
	}
	return runResult(&run)
}

// runResult is an error for a failed or canceled run, so scripts can check
// the exit code.
func runResult(run *api.DeploymentRun) error {
	if run.Status != "failed" && run.Status != "canceled" {
		return nil
	}
	msg := "run " + shortID(run.UID) + " " + run.Status
	if run.LastFailure != "" {
		msg += ": " + run.LastFailure
	}
	return errors.New(msg)
}

// Runs lists a deployment's runs, newest first.
func Runs(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading runs for "+strings.TrimSpace(ref))
	defer spin.Stop()
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	runs, err := rt.API().ListDeploymentRuns(ctx, strings.TrimSpace(rt.Config.Workspace), deployment.UID)
	if err != nil {
		return err
	}
	spin.Stop()

	out := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(out, runs)
	}
	if len(runs) == 0 {
		fmt.Fprintf(out, "%s has no deploys yet.\n", deployment.Slug)
		return nil
	}
	if err := renderRuns(out, runs); err != nil {
		return err
	}
	fmt.Fprintln(rt.ErrOut(), term.Muted(rt.ErrOut(), "Show a run's log with: rumpty deploy logs "+deployment.Slug+" --run <RUN>"))
	return nil
}

// renderRuns prints runs as a table, in the order given.
func renderRuns(out io.Writer, runs []api.DeploymentRun) error {
	table := term.NewTable(out, "RUN", "STATUS", "TRIGGER", "STARTED", "COMMIT")
	for i := range runs {
		r := &runs[i]
		table.Row(term.Bold(out, shortID(r.UID)), term.StatusBadge(out, r.Status), strings.ReplaceAll(r.Trigger, "_", " "),
			formatTime(r.CreatedAt, "2006-01-02 15:04"), truncate(firstLine(r.CommitMessage), 50))
	}
	return table.Render()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func pickRun(runs []api.DeploymentRun, runRef, slug string) (api.DeploymentRun, error) {
	if len(runs) == 0 {
		return api.DeploymentRun{}, fmt.Errorf("%s has no deploys yet", slug)
	}
	runRef = strings.TrimSpace(runRef)
	if runRef == "" {
		return runs[0], nil
	}
	if len(runRef) < minRunPrefix {
		return api.DeploymentRun{}, fmt.Errorf("--run needs at least %d characters of the run id", minRunPrefix)
	}
	var matches []api.DeploymentRun
	for i := range runs {
		if strings.HasPrefix(runs[i].UID, runRef) {
			matches = append(matches, runs[i])
		}
	}
	switch len(matches) {
	case 0:
		return api.DeploymentRun{}, fmt.Errorf("run %q not found for %s", runRef, slug)
	case 1:
		return matches[0], nil
	default:
		return api.DeploymentRun{}, fmt.Errorf("run %q matches %d runs of %s; use more of the id", runRef, len(matches), slug)
	}
}

func runSummary(run *api.DeploymentRun) string {
	parts := []string{"Run " + shortID(run.UID), run.Status}
	if run.Trigger != "" {
		parts = append(parts, strings.ReplaceAll(run.Trigger, "_", " "))
	}
	if t := formatTime(run.CreatedAt, "2006-01-02 15:04"); t != "" {
		parts = append(parts, t)
	}
	if msg := firstLine(run.CommitMessage); msg != "" {
		parts = append(parts, fmt.Sprintf("%q", msg))
	}
	return strings.Join(parts, " · ")
}

func formatLogLine(w io.Writer, line *api.DeploymentLogLine) string {
	msg := strings.TrimRight(line.Message, "\n")
	if t := formatTime(line.OccurredAt, "15:04:05"); t != "" {
		return term.Muted(w, t) + "  " + msg
	}
	return msg
}

func formatTime(value, layout string) string {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	return t.Local().Format(layout)
}

// shortIDLen keeps the first 12 hex digits of a run id. Run ids are UUIDv7,
// which start with the creation time in milliseconds, so 8 digits are shared
// by runs started a minute apart, while 12 differ unless two runs start in
// the same millisecond.
const shortIDLen = 13

func shortID(uid string) string {
	if len(uid) > shortIDLen {
		return uid[:shortIDLen]
	}
	return uid
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

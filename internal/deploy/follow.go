package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Tests shorten these.
var (
	followPollInterval = 3 * time.Second
	reconnectDelay     = 2 * time.Second
	maxReconnectDelay  = 30 * time.Second
	finishDrain        = time.Second
	appQuietHint       = 15 * time.Second
)

// maxReconnects is how many failed connections in a row end a stream.
const maxReconnects = 5

// seenLimit bounds the keys kept for dropping repeated lines; only lines
// replayed after a (re)connect repeat, and those are recent.
const seenLimit = 20000

var finishedRunStatus = map[string]bool{"ready": true, "failed": true, "canceled": true}

// FollowRun prints a run's log as it is written and returns when the run
// finishes, with an error if it failed or was canceled. Ctrl-C stops it
// without an error. With compact it shows the run's progress as a list of
// stages instead of its log, and the end of the log if it fails.
func FollowRun(ctx context.Context, rt *app.Runtime, ref, runRef string, format term.OutputFormat, compact bool) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Loading logs for "+strings.TrimSpace(ref))
	deployment, run, err := findRun(ctx, rt, ref, runRef)
	spin.Stop()
	if err != nil {
		return err
	}
	if finishedRunStatus[run.Status] {
		fmt.Fprintln(w, term.Muted(w, runSummary(&run)))
	} else {
		fmt.Fprintln(w, term.Muted(w, runSummary(&run)+" · following, Ctrl-C to stop"))
	}
	var progress *buildProgress
	if compact && format != term.OutputJSON {
		progress = newBuildProgress(term.NewTasks(w, stepLabelWidth), deployment.Slug, strings.TrimSpace(rt.Config.Workspace))
	}
	return followRun(ctx, rt, &deployment, &run, format, progress)
}

func findRun(ctx context.Context, rt *app.Runtime, ref, runRef string) (api.Deployment, api.DeploymentRun, error) {
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return api.Deployment{}, api.DeploymentRun{}, err
	}
	runs, err := rt.API().ListDeploymentRuns(ctx, strings.TrimSpace(rt.Config.Workspace), deployment.UID)
	if err != nil {
		return api.Deployment{}, api.DeploymentRun{}, err
	}
	run, err := pickRun(runs, runRef, deployment.Slug)
	return deployment, run, err
}

func followRun(ctx context.Context, rt *app.Runtime, deployment *api.Deployment, run *api.DeploymentRun, format term.OutputFormat, progress *buildProgress) error {
	w := rt.ErrOut()
	workspace := strings.TrimSpace(rt.Config.Workspace)
	printer := newLinePrinter(rt.Streams.Out, format)
	var out io.Writer = &lockedWriter{w: w}
	if progress != nil {
		logCtx := ctx
		progress.savedLog = func() ([]api.DeploymentLogLine, error) {
			return rt.API().ListDeploymentRunLogs(logCtx, workspace, deployment.UID, run.UID)
		}
		printer = progress.printer()
		progress.begin(run)
		out = progress.steps
		defer progress.close()
	}
	if finishedRunStatus[run.Status] {
		lines, err := rt.API().ListDeploymentRunLogs(ctx, workspace, deployment.UID, run.UID)
		if err != nil {
			return err
		}
		for i := range lines {
			printer.print(lines[i])
		}
		if progress != nil {
			progress.savedLog = nil
			return progress.finish(run)
		}
		return runResult(run)
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	streamDone := make(chan error, 1)
	go func() {
		streamDone <- keepStreaming(ctx, out, w, printer, func(ctx context.Context) error {
			return rt.API().StreamDeploymentRunLogs(ctx, workspace, deployment.UID, run.UID, printer.print)
		})
	}()
	finish := func(err error) error {
		stop()
		<-streamDone
		return err
	}
	interrupted := func() error {
		err := finish(nil)
		if progress != nil {
			progress.interrupt()
		}
		return err
	}

	ticker := time.NewTicker(followPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return interrupted()
		case err := <-streamDone:
			streamDone <- err
			if err == nil {
				return interrupted()
			}
			if progress != nil && ctx.Err() == nil {
				if isClientError(err) {
					progress.abort()
				} else {
					progress.lost()
				}
			}
			return finish(err)
		case <-ticker.C:
			current, err := rt.API().GetDeploymentRun(ctx, workspace, deployment.UID, run.UID)
			if isClientError(err) {
				err = finish(err)
				if progress != nil {
					progress.abort()
				}
				return err
			}
			if err != nil {
				continue
			}
			if !finishedRunStatus[current.Status] {
				if progress != nil {
					progress.status(&current)
				}
				continue
			}
			select {
			case <-time.After(finishDrain):
			case <-ctx.Done():
			}
			if err := finish(nil); err != nil {
				return err
			}
			if progress != nil {
				return progress.finish(&current)
			}
			return finishRun(w, &current)
		}
	}
}

// FollowApp prints the running app's output until Ctrl-C.
func FollowApp(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Connecting to "+strings.TrimSpace(ref))
	deployment, err := Find(ctx, rt, ref)
	spin.Stop()
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	fmt.Fprintln(w, term.Muted(w, "Showing output from "+deployment.Slug+" · Ctrl-C to stop"))

	printer := newLinePrinter(rt.Streams.Out, format)
	out := &lockedWriter{w: w}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var hint sync.WaitGroup
	hint.Add(1)
	go func() {
		defer hint.Done()
		select {
		case <-time.After(appQuietHint):
			if printer.count() == 0 {
				fmt.Fprintln(out, term.Muted(w, "No output yet. If the app has scaled to zero, open its URL to wake it, then run this again."))
			}
		case <-ctx.Done():
		}
	}()
	var session string
	err = keepStreaming(ctx, out, w, printer, func(ctx context.Context) error {
		return rt.API().StreamDeploymentAppLogs(ctx, workspace, deployment.UID, session,
			func(s string) { session = s }, printer.print)
	})
	stop()
	hint.Wait()
	return err
}

// keepStreaming runs stream until ctx ends, reconnecting with backoff when the
// connection drops. It gives up after maxReconnects failures in a row with no
// new lines, and at once on client errors such as 401 or 404. out is where
// messages go; style decides their colour.
func keepStreaming(ctx context.Context, out, style io.Writer, printer *linePrinter, stream func(context.Context) error) error {
	delay := reconnectDelay
	failures := 0
	for {
		before := printer.count()
		err := stream(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if isClientError(err) {
			return err
		}
		if printer.count() > before {
			failures, delay = 0, reconnectDelay
		}
		failures++
		if failures > maxReconnects {
			if err == nil {
				err = errors.New("the log stream keeps closing")
			}
			return fmt.Errorf("gave up after %d reconnects: %w", maxReconnects, err)
		}
		fmt.Fprintln(out, term.Muted(style, "Connection lost; reconnecting…"))
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil
		}
		delay = min(delay*2, maxReconnectDelay)
	}
}

func isClientError(err error) bool {
	var apiErr *api.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500
}

func finishRun(w io.Writer, run *api.DeploymentRun) error {
	if err := runResult(run); err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Run "+shortID(run.UID)+" is "+run.Status))
	return nil
}

// lockedWriter lets goroutines share stderr without interleaving writes.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// lineKey identifies a log line across the stream's replay of saved lines
// and its live copies. The live copy of a line has its own uid and a
// nanosecond timestamp, while the saved copy is rounded to microseconds, so
// the key is the content plus the time to the microsecond.
func lineKey(line *api.DeploymentLogLine) string {
	at := line.OccurredAt
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(at)); err == nil {
		at = t.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	}
	if at == "" {
		return "uid:" + line.UID
	}
	return at + "\x00" + line.Step + "\x00" + line.Stream + "\x00" + line.Instance + "\x00" + line.Message
}

// linePrinter prints each log line once; the stream replays saved lines that
// are also sent live, and a reconnect replays them again. With JSON output
// it prints one object per line.
type linePrinter struct {
	mu      sync.Mutex
	write   func(*api.DeploymentLogLine)
	seen    map[string]bool
	order   []string
	printed int
}

func newLinePrinter(out io.Writer, format term.OutputFormat) *linePrinter {
	return newLinePrinterFunc(func(line *api.DeploymentLogLine) {
		if format == term.OutputJSON {
			data, err := json.Marshal(line)
			if err == nil {
				fmt.Fprintln(out, string(data))
			}
			return
		}
		fmt.Fprintln(out, formatLogLine(out, line))
	})
}

func newLinePrinterFunc(write func(*api.DeploymentLogLine)) *linePrinter {
	return &linePrinter{write: write, seen: map[string]bool{}}
}

func (p *linePrinter) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.printed
}

func (p *linePrinter) print(line api.DeploymentLogLine) { //nolint:gocritic // matches the API's onLine callback
	p.mu.Lock()
	defer p.mu.Unlock()
	key := lineKey(&line)
	if p.seen[key] {
		return
	}
	p.seen[key] = true
	p.order = append(p.order, key)
	if len(p.order) > seenLimit {
		delete(p.seen, p.order[0])
		p.order = p.order[1:]
	}
	p.printed++
	p.write(&line)
}

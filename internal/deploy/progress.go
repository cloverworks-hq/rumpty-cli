package deploy

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const failureTailLines = 40

var (
	buildKitLine    = regexp.MustCompile(`^#\d+ `)
	buildKitOutput  = regexp.MustCompile(`^#\d+ \d+\.\d+ `)
	errorishMessage = regexp.MustCompile(`(?i)error|fail|denied|not found|could not|cannot|unable|invalid|missing|exit code`)
)

type buildProgress struct {
	w        io.Writer
	slug     string
	started  time.Time
	savedLog func() ([]api.DeploymentLogLine, error)

	mu     sync.Mutex
	spin   *term.Spinner
	phase  string
	phases map[string]bool
	tail   []api.DeploymentLogLine
}

func newBuildProgress(w io.Writer, slug string, savedLog func() ([]api.DeploymentLogLine, error)) *buildProgress {
	return &buildProgress{w: w, slug: slug, started: time.Now(), savedLog: savedLog, phases: map[string]bool{}}
}

func (b *buildProgress) printer() *linePrinter {
	return newLinePrinterFunc(b.add)
}

func (b *buildProgress) start() {
	if term.IsInteractive(b.w) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.setPhase("Waiting for the build to start")
	}
}

func (b *buildProgress) add(line *api.DeploymentLogLine) {
	msg := strings.TrimSpace(line.Message)
	if msg == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if line.Stream == "progress" {
		phase := strings.TrimSuffix(msg, ".")
		if !b.phases[phase] {
			b.phases[phase] = true
			b.setPhase(phase)
		}
		return
	}
	if len(b.phases) == 0 && b.phase != "Building" {
		b.setPhase("Building")
	}
	b.tail = b.keep(b.tail, line)
}

func (b *buildProgress) keep(tail []api.DeploymentLogLine, line *api.DeploymentLogLine) []api.DeploymentLogLine {
	msg := strings.TrimSpace(line.Message)
	if msg == "" || line.Stream == "progress" || isBuildNoise(msg) || b.phases[strings.TrimSuffix(msg, ".")] {
		return tail
	}
	if n := len(tail); n > 0 && strings.TrimSpace(tail[n-1].Message) == msg {
		return tail
	}
	tail = append(tail, *line)
	if len(tail) > failureTailLines {
		tail = tail[1:]
	}
	return tail
}

func (b *buildProgress) setPhase(phase string) {
	b.phase = phase
	if b.spin == nil {
		b.spin = term.StartSpinner(b.w, phase)
		return
	}
	b.spin.Update(phase)
}

func (b *buildProgress) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.spin == nil || !term.IsInteractive(b.w) {
		return b.w.Write(p)
	}
	b.spin.Stop()
	n, err := b.w.Write(p)
	b.spin = term.StartSpinner(b.w, b.phase)
	return n, err
}

func (b *buildProgress) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.spin.Stop()
}

func (b *buildProgress) finish(run *api.DeploymentRun) error {
	b.stop()
	w := b.w
	err := runResult(run)
	if err == nil {
		fmt.Fprintln(w, term.Success(w, "Run "+shortID(run.UID)+" is "+run.Status+" in "+term.Elapsed(b.took(run))))
		return nil
	}
	tail := b.failureTail()
	if len(tail) > 0 {
		fmt.Fprintln(w, term.Muted(w, "Last lines of the log:"))
		for i := range tail {
			fmt.Fprintln(w, formatLogLine(w, &tail[i]))
		}
	}
	b.hint(run.UID)
	return err
}

func (b *buildProgress) hint(runUID string) {
	fmt.Fprintln(b.w, term.Muted(b.w, "Full log: rumpty deploy logs "+b.slug+" --run "+shortID(runUID)))
}

func (b *buildProgress) failureTail() []api.DeploymentLogLine {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.savedLog == nil {
		return b.tail
	}
	lines, err := b.savedLog()
	if err != nil {
		return b.tail
	}
	var tail []api.DeploymentLogLine
	for i := range lines {
		tail = b.keep(tail, &lines[i])
	}
	return tail
}

func (b *buildProgress) took(run *api.DeploymentRun) time.Duration {
	created, err1 := time.Parse(time.RFC3339Nano, strings.TrimSpace(run.CreatedAt))
	finished, err2 := time.Parse(time.RFC3339Nano, strings.TrimSpace(run.FinishedAt))
	if err1 == nil && err2 == nil && !finished.Before(created) {
		return finished.Sub(created)
	}
	return time.Since(b.started)
}

func isBuildNoise(msg string) bool {
	if strings.HasPrefix(msg, "$ ") || strings.HasPrefix(msg, "Fetching from ") {
		return true
	}
	if errorishMessage.MatchString(msg) {
		return false
	}
	if strings.HasPrefix(msg, "INFO ") {
		return true
	}
	if buildKitLine.MatchString(msg) {
		return !buildKitOutput.MatchString(msg)
	}
	return strings.Contains(msg, " written to /workspace/")
}

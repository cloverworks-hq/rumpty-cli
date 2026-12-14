package deploy

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const failureTailLines = 40

const (
	stepLabelWidth = 20
	labelPrepare   = "Preparing source"
	labelUpload    = "Uploading source"
	labelCreate    = "Creating app"
	labelToml      = "Applying rumpty.toml"
	labelStart     = "Starting deploy"
	labelBuild     = "Building application"
	labelRelease   = "Starting application"
)

var (
	buildKitLine    = regexp.MustCompile(`^#\d+ `)
	buildKitOutput  = regexp.MustCompile(`^#\d+ \d+\.\d+ `)
	errorishMessage = regexp.MustCompile(`(?i)error|fail|denied|not found|could not|cannot|unable|invalid|missing|exit code`)
)

type runStage int

const (
	stageNone runStage = iota
	stageStart
	stageBuild
	stageRelease
)

var stageLabels = map[runStage]string{
	stageStart:   labelStart,
	stageBuild:   labelBuild,
	stageRelease: labelRelease,
}

var stepStages = map[string]runStage{
	"queued":                      stageStart,
	"waiting_for_machine":         stageStart,
	"preparing_build":             stageStart,
	"preparing_build_environment": stageStart,
	"cloning":                     stageBuild,
	"detecting":                   stageBuild,
	"building":                    stageBuild,
	"pushing":                     stageBuild,
	"complete":                    stageBuild,
	"checking_image":              stageRelease,
}

var statusStages = map[string]runStage{
	"deploying": stageRelease,
}

type buildProgress struct {
	steps     *term.Tasks
	slug      string
	workspace string
	retry     string
	since     time.Time
	savedLog  func() ([]api.DeploymentLogLine, error)

	mu       sync.Mutex
	run      string
	stage    runStage
	stageAt  time.Time
	detail   string
	progress bool
	phases   map[string]bool
	tail     []api.DeploymentLogLine
}

func newBuildProgress(steps *term.Tasks, slug, workspace string) *buildProgress {
	return &buildProgress{steps: steps, slug: slug, workspace: workspace, phases: map[string]bool{}}
}

func (b *buildProgress) printer() *linePrinter {
	return newLinePrinterFunc(b.add)
}

func (b *buildProgress) begin(run *api.DeploymentRun) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.run = run.UID
	if b.stage != stageNone {
		return
	}
	b.stage, b.stageAt = stageStart, parseTime(run.CreatedAt)
	if !b.steps.Running() {
		b.steps.Start(labelStart, "")
	}
	b.advance(statusStages[run.Status], time.Time{}, "")
}

func (b *buildProgress) add(line *api.DeploymentLogLine) {
	msg := strings.TrimSpace(line.Message)
	if msg == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st, known := stepStages[line.Step]
	if line.Stream == "progress" {
		b.progress = true
		phase := strings.TrimSuffix(msg, ".")
		seen := b.phases[phase]
		b.phases[phase] = true
		if known && st > b.stage {
			b.advance(st, parseTime(line.OccurredAt), phase)
			return
		}
		if !seen && (!known || st == b.stage) {
			b.detail = phase
			b.steps.Detail(phase)
		}
		return
	}
	switch {
	case known:
		b.advance(st, parseTime(line.OccurredAt), "")
	case !b.progress:
		b.advance(stageBuild, parseTime(line.OccurredAt), "")
	}
	b.tail = b.keep(b.tail, line)
}

func (b *buildProgress) status(run *api.DeploymentRun) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advance(statusStages[run.Status], time.Time{}, "")
}

func (b *buildProgress) advance(st runStage, at time.Time, detail string) {
	if st <= b.stage {
		return
	}
	if b.stage != stageNone {
		b.steps.Finish(term.TaskDone, b.doneDetail(), since(b.stageAt, at))
	}
	b.steps.Start(stageLabels[st], detail)
	b.stage, b.stageAt, b.detail = st, at, detail
}

func (b *buildProgress) doneDetail() string {
	if b.stage == stageStart {
		return runDetail(b.run)
	}
	return ""
}

func since(start, end time.Time) time.Duration {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return 0
	}
	return max(end.Sub(start), time.Nanosecond)
}

func parseTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}
	}
	return t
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

func (b *buildProgress) close() {
	b.steps.Close()
}

func (b *buildProgress) interrupt() {
	b.steps.Finish(term.TaskStopped, "still running", 0)
	b.steps.Close()
	fmt.Fprintln(b.steps)
}

func (b *buildProgress) abort() {
	b.mu.Lock()
	detail := b.detail
	b.mu.Unlock()
	b.steps.Finish(term.TaskFailed, detail, 0)
	b.steps.Close()
}

func (b *buildProgress) lost() {
	b.steps.Finish(term.TaskStopped, "lost the log stream", 0)
	b.steps.Close()
	b.nextSteps(false)
}

func (b *buildProgress) finish(run *api.DeploymentRun) error {
	b.mu.Lock()
	took := since(b.stageAt, parseTime(run.FinishedAt))
	detail, done := b.detail, b.doneDetail()
	b.mu.Unlock()
	w := b.steps
	err := runResult(run)
	if err == nil {
		b.steps.Finish(term.TaskDone, done, took)
		b.steps.Close()
		summary := "Deployment successful"
		if total := b.took(run); total > 0 {
			summary += " in " + term.Duration(total)
		}
		b.steps.Result(term.TaskDone, summary)
		return nil
	}
	headline, result := "Deployment failed", term.TaskFailed
	if run.Status == "canceled" {
		headline, result = "Deployment canceled", term.TaskStopped
	}
	b.steps.Finish(result, detail, took)
	b.steps.Close()
	b.steps.Result(result, headline)
	if tail := b.failureTail(); len(tail) > 0 {
		fmt.Fprintf(w, "\n  %s\n", term.Bold(w, "Last lines of the log"))
		for i := range tail {
			fmt.Fprintln(w, "    "+formatLogLine(w, &tail[i]))
		}
	}
	b.nextSteps(true)
	fmt.Fprintln(w)
	return err
}

func (b *buildProgress) nextSteps(failed bool) {
	w := b.steps
	logs := "rumpty deploy logs " + b.slug + " --run " + shortID(b.run)
	if b.workspace != "" {
		logs += " --ws " + b.workspace
	}
	rows := [][2]string{{"See the full log:", logs}}
	if failed && b.retry != "" {
		rows = append(rows, [2]string{"Stream the full log next time:", b.retry})
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	fmt.Fprintf(w, "\n  %s\n", term.Bold(w, "Next steps"))
	for _, r := range rows {
		fmt.Fprintf(w, "    %s  %s\n", term.Muted(w, r[0]+strings.Repeat(" ", width-len(r[0]))), r[1])
	}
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
	if !b.since.IsZero() {
		return time.Since(b.since)
	}
	return since(parseTime(run.CreatedAt), parseTime(run.FinishedAt))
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

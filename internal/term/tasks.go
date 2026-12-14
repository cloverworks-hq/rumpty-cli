package term

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	xterm "github.com/charmbracelet/x/term"
)

type TaskResult int

const (
	TaskDone TaskResult = iota
	TaskFailed
	TaskStopped
)

const (
	taskDetailWidth  = 24
	taskTimeWidth    = 7
	taskDefaultWidth = 80
	taskShowElapsed  = time.Second
)

type Tasks struct {
	w          io.Writer
	labelWidth int
	live       bool
	color      bool
	width      func() int
	now        func() time.Time

	mu      sync.Mutex
	running bool
	label   string
	detail  string
	started time.Time
	frame   int
	shown   bool
	ticker  chan struct{}
}

func NewTasks(w io.Writer, labelWidth int) *Tasks {
	interactive := IsInteractive(w)
	return &Tasks{
		w:          w,
		labelWidth: labelWidth,
		live:       interactive && os.Getenv("CI") == "",
		color:      interactive,
		width:      func() int { return terminalWidth(w) },
		now:        time.Now,
	}
}

func terminalWidth(w io.Writer) int {
	if f, ok := w.(*os.File); ok {
		if width, _, err := xterm.GetSize(f.Fd()); err == nil && width > 0 {
			return width
		}
	}
	return taskDefaultWidth
}

func (t *Tasks) Start(label, detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		t.finishLocked(TaskDone, t.detail, 0)
	}
	t.running, t.label, t.detail, t.started, t.frame = true, label, detail, t.now(), 0
	if !t.live {
		t.printLocked(t.row("›", label, detail, "", 0))
		return
	}
	if t.ticker == nil {
		t.ticker = make(chan struct{})
		go t.animate(t.ticker)
	}
	t.drawLocked()
}

func (t *Tasks) Detail(detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.running || detail == t.detail {
		return
	}
	t.detail = detail
	if !t.live {
		if detail != "" {
			t.printLocked(t.row("›", t.label, detail, "", 0))
		}
		return
	}
	t.drawLocked()
}

func (t *Tasks) Running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running
}

func (t *Tasks) Finish(result TaskResult, detail string, took time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		t.finishLocked(result, detail, took)
	}
}

func (t *Tasks) finishLocked(result TaskResult, detail string, took time.Duration) {
	if took <= 0 {
		took = t.now().Sub(t.started)
	}
	t.running = false
	t.printLocked(t.row(t.mark(result), t.label, detail, Duration(took), t.lineWidth()))
}

func (t *Tasks) Result(result TaskResult, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		t.finishLocked(TaskStopped, t.detail, 0)
	}
	style := &successStyle
	switch result {
	case TaskFailed:
		style = &errorStyle
	case TaskStopped:
		style = &warningStyle
	}
	t.clearLocked()
	_, _ = fmt.Fprintf(t.w, "\n  %s %s\n", t.mark(result), t.style(style, text))
}

func (t *Tasks) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clearLocked()
	n, err := t.w.Write(p)
	if t.running && t.live {
		t.drawLocked()
	}
	return n, err
}

func (t *Tasks) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		t.finishLocked(TaskStopped, t.detail, 0)
	}
	if t.ticker != nil {
		close(t.ticker)
		t.ticker = nil
	}
}

func (t *Tasks) animate(stop chan struct{}) {
	tick := time.NewTicker(spinnerInterval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			t.mu.Lock()
			if t.running && t.ticker == stop {
				t.frame++
				t.drawLocked()
			}
			t.mu.Unlock()
		}
	}
}

func (t *Tasks) lineWidth() int {
	if !t.live {
		return 0
	}
	return t.width() - 1
}

func (t *Tasks) drawLocked() {
	elapsed := ""
	if d := t.now().Sub(t.started); d >= taskShowElapsed {
		elapsed = Duration(d.Truncate(time.Second))
		if d < time.Minute {
			elapsed = fmt.Sprintf("%ds", int(d.Seconds()))
		}
	}
	frame := t.style(&accentStyle, spinnerFrames[t.frame%len(spinnerFrames)])
	_, _ = fmt.Fprint(t.w, "\r\033[K"+t.row(frame, t.label, t.detail, elapsed, t.lineWidth()))
	t.shown = true
}

func (t *Tasks) clearLocked() {
	if t.shown {
		_, _ = fmt.Fprint(t.w, "\r\033[K")
		t.shown = false
	}
}

func (t *Tasks) printLocked(line string) {
	t.clearLocked()
	_, _ = fmt.Fprintln(t.w, line)
}

func (t *Tasks) mark(result TaskResult) string {
	switch result {
	case TaskFailed:
		return t.style(&redStyle, "✗")
	case TaskStopped:
		return t.style(&yellowStyle, "-")
	default:
		return t.style(&greenStyle, "✓")
	}
}

func (t *Tasks) style(style *lipgloss.Style, s string) string {
	if !t.color || s == "" {
		return s
	}
	return style.Render(s)
}

func (t *Tasks) row(mark, label, detail, took string, width int) string {
	head := "  " + mark + " " + padRight(label, t.labelWidth)
	if took != "" {
		line := t.compose(head, padRight(detail, taskDetailWidth), padLeft(took, taskTimeWidth), true)
		if width <= 0 || ansi.StringWidth(line) <= width {
			return line
		}
	} else if line := t.compose(head, detail, "", false); width <= 0 || ansi.StringWidth(line) <= width {
		return line
	}
	room := width - ansi.StringWidth(head) - 2
	if took != "" {
		room -= ansi.StringWidth(took) + 2
	}
	switch {
	case room < 2:
		detail = ""
	case ansi.StringWidth(detail) > room:
		detail = ansi.Truncate(detail, room, "…")
	}
	line := t.compose(head, detail, took, false)
	if ansi.StringWidth(line) > width {
		line = ansi.Truncate(line, width, "…")
	}
	return line
}

func (t *Tasks) compose(head, detail, took string, aligned bool) string {
	line := head
	if aligned || strings.TrimSpace(detail) != "" {
		line += "  " + t.style(&mutedStyle, detail)
	}
	if took != "" {
		line += "  " + t.style(&mutedStyle, took)
	}
	return strings.TrimRight(line, " ")
}

func padRight(s string, width int) string {
	if gap := width - ansi.StringWidth(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

func padLeft(s string, width int) string {
	if gap := width - ansi.StringWidth(s); gap > 0 {
		return strings.Repeat(" ", gap) + s
	}
	return s
}

func Duration(d time.Duration) string {
	d = max(d, 0)
	if d < 10*time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

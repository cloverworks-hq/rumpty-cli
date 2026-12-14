package term

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }

func testTasks(w *bytes.Buffer, live bool, width int) (*Tasks, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)}
	tasks := NewTasks(w, 16)
	tasks.live = live
	tasks.width = func() int { return width }
	tasks.now = clock.now
	return tasks, clock
}

func screen(s string) []string {
	var lines []string
	cur := ""
	for len(s) > 0 {
		switch {
		case strings.HasPrefix(s, "\r\033[K"):
			cur, s = "", s[4:]
		case s[0] == '\r':
			cur, s = "", s[1:]
		case s[0] == '\n':
			lines, cur, s = append(lines, cur), "", s[1:]
		default:
			cur, s = cur+s[:1], s[1:]
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func TestTasks_plainPrintsOneLinePerChange(t *testing.T) {
	var out bytes.Buffer
	tasks, clock := testTasks(&out, false, 0)
	tasks.Start("Preparing source", "4 files")
	clock.add(120 * time.Millisecond)
	tasks.Finish(TaskDone, "4 files · 366 B", 0)
	tasks.Start("Building", "")
	tasks.Detail("Building image")
	tasks.Detail("Building image")
	_, _ = tasks.Write([]byte("Connection lost; reconnecting…\n"))
	clock.add(98 * time.Second)
	tasks.Finish(TaskFailed, "Building image", 0)
	tasks.Start("Starting", "")
	tasks.Finish(TaskDone, "", 75*time.Minute)
	tasks.Start("Waiting", "")
	clock.add(3 * time.Second)
	tasks.Close()
	tasks.Close()
	tasks.Result(TaskFailed, "Deployment failed: exit code 1")

	assert.Equal(t, ""+
		"  › Preparing source  4 files\n"+
		"  ✓ Preparing source  4 files · 366 B              0.1s\n"+
		"  › Building\n"+
		"  › Building          Building image\n"+
		"Connection lost; reconnecting…\n"+
		"  ✗ Building          Building image             1m 38s\n"+
		"  › Starting\n"+
		"  ✓ Starting                                     1h 15m\n"+
		"  › Waiting\n"+
		"  - Waiting                                        3.0s\n"+
		"\n  ✗ Deployment failed: exit code 1\n", out.String())
	assert.NotContains(t, out.String(), "\033")
}

func TestTasks_liveAnimatesOneLineInPlace(t *testing.T) {
	var out bytes.Buffer
	tasks, clock := testTasks(&out, true, 80)
	tasks.Start("Preparing source", "4 files")
	clock.add(200 * time.Millisecond)
	tasks.Finish(TaskDone, "4 files · 366 B", 0)
	tasks.Start("Building", "")
	clock.add(12 * time.Second)
	tasks.Detail("Building image")
	assert.Equal(t, "  ⠋ Building          Building image                12s", screen(out.String())[1])
	_, _ = tasks.Write([]byte("Connection lost; reconnecting…\n"))
	clock.add(65 * time.Second)
	tasks.Detail("Pushing image")
	assert.True(t, strings.HasSuffix(out.String(), "\r\033[K  ⠋ Building          Pushing image              1m 17s"), out.String())
	tasks.Finish(TaskDone, "", 0)
	tasks.Close()
	tasks.Result(TaskDone, "Deployment successful in 1m 17s")

	assert.Equal(t, []string{
		"  ✓ Preparing source  4 files · 366 B              0.2s",
		"Connection lost; reconnecting…",
		"  ✓ Building                                     1m 17s",
		"",
		"  ✓ Deployment successful in 1m 17s",
	}, screen(out.String()))
	assert.Equal(t, 4, strings.Count(out.String(), "\r\033[K  ⠋ Building"), "each change redraws the same line")
}

func TestTasks_narrowTerminalsNeverWrap(t *testing.T) {
	var out bytes.Buffer
	tasks, clock := testTasks(&out, true, 32)
	tasks.Start("Building application", "Waiting for a machine to start the build")
	clock.add(42 * time.Second)
	tasks.Detail("Pushing image to registry")
	frames := strings.Split(out.String(), "\r\033[K")
	for _, frame := range frames {
		assert.LessOrEqual(t, ansi.StringWidth(frame), 31, frame)
	}
	assert.Equal(t, "  ⠋ Building application  42s", frames[len(frames)-1], "the detail gives way first")
	tasks.Finish(TaskDone, "a long detail that does not fit", 0)
	tasks.Close()
	last := screen(out.String())
	assert.Equal(t, "  ✓ Building application  42s", last[len(last)-1])

	out.Reset()
	tasks, _ = testTasks(&out, true, 40)
	tasks.Start("Uploading", "")
	tasks.Detail("Waiting for a machine to start the build")
	assert.Equal(t, "  ⠋ Uploading         Waiting for a ma…", screen(out.String())[0])
	tasks.Close()
}

func TestTasks_liveRedrawsAfterAWrite(t *testing.T) {
	var out bytes.Buffer
	tasks, _ := testTasks(&out, true, 80)
	tasks.Start("Uploading", "366 B")
	out.Reset()
	_, _ = tasks.Write([]byte("note\n"))
	assert.Equal(t, "\r\033[Knote\n\r\033[K  ⠋ Uploading         366 B", out.String())
	tasks.Close()
}

func TestTasks_animates(t *testing.T) {
	var out lockedBuffer
	tasks := NewTasks(&out, 8)
	tasks.live = true
	tasks.width = func() int { return 80 }
	tasks.Start("Waiting", "")
	assert.Eventually(t, func() bool { return strings.Contains(out.String(), spinnerFrames[1]) }, 5*time.Second, 10*time.Millisecond)
	tasks.Close()
}

func TestNewTasks_isPlainWithoutATerminalWithNO_COLORAndInCI(t *testing.T) {
	var buf bytes.Buffer
	tasks := NewTasks(&buf, 10)
	assert.False(t, tasks.live)
	assert.False(t, tasks.color)

	t.Setenv("NO_COLOR", "1")
	tasks = NewTasks(os.Stderr, 10)
	assert.False(t, tasks.live)
	assert.False(t, tasks.color)

	t.Setenv("NO_COLOR", "")
	t.Setenv("CI", "true")
	assert.False(t, NewTasks(os.Stderr, 10).live)
}

func TestTasks_stylesTextWrittenThroughIt(t *testing.T) {
	var buf bytes.Buffer
	tasks := NewTasks(&buf, 10)
	assert.Equal(t, "note", Muted(tasks, "note"))
	assert.False(t, IsInteractive(tasks), "spinners started on a task list print status lines instead of fighting it")
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                          "0.0s",
		0:                                     "0.0s",
		420 * time.Millisecond:                "0.4s",
		9940 * time.Millisecond:               "9.9s",
		10 * time.Second:                      "10s",
		59*time.Second + 600*time.Millisecond: "1m 00s",
		116 * time.Second:                     "1m 56s",
		2*time.Hour + 3*time.Minute:           "2h 03m",
	} {
		assert.Equal(t, want, Duration(d), d.String())
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestHyperlinksSupported(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{name: "unknown terminal", want: false},
		{name: "apple terminal", env: map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, want: false},
		{name: "iterm", env: map[string]string{"TERM_PROGRAM": "iTerm.app"}, want: true},
		{name: "windows terminal", env: map[string]string{"WT_SESSION": "x"}, want: true},
		{name: "new vte", env: map[string]string{"VTE_VERSION": "7600"}, want: true},
		{name: "old vte", env: map[string]string{"VTE_VERSION": "4800"}, want: false},
		{name: "kitty", env: map[string]string{"TERM": "xterm-kitty"}, want: true},
		{name: "tmux hides it", env: map[string]string{"TERM_PROGRAM": "iTerm.app", "TMUX": "/tmp/x"}, want: false},
		{name: "forced on", env: map[string]string{"FORCE_HYPERLINK": "1", "TMUX": "/tmp/x"}, want: true},
		{name: "forced off", env: map[string]string{"FORCE_HYPERLINK": "0", "TERM_PROGRAM": "iTerm.app"}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"FORCE_HYPERLINK", "TMUX", "TERM", "TERM_PROGRAM", "WT_SESSION", "KONSOLE_VERSION", "KITTY_WINDOW_ID", "VTE_VERSION"} {
				t.Setenv(k, tc.env[k])
				if _, ok := tc.env[k]; !ok {
					_ = os.Unsetenv(k)
				}
			}
			assert.Equal(t, tc.want, hyperlinksSupported())
		})
	}
}

func TestHyperlink(t *testing.T) {
	var buf bytes.Buffer
	t.Setenv("FORCE_HYPERLINK", "1")
	assert.Equal(t, "https://a.example.app", Hyperlink(&buf, "https://a.example.app"), "no escapes off a terminal")
	assert.Equal(t, "\x1b]8;;https://a.example.app\x1b\\link\x1b]8;;\x1b\\", osc8("https://a.example.app", "link"))
	assert.Equal(t, "link", osc8("https://a.example.app/\x1b]8;;evil", "link"), "a url can't smuggle escape codes")
}

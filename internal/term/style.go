package term

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

var (
	boldStyle  = lipgloss.NewStyle().Bold(true)
	mutedStyle = lipgloss.NewStyle().Faint(true)
	linkStyle  = lipgloss.NewStyle().Underline(true).Foreground(skyBlue)
	errorStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
)

// IsInteractive reports whether w is a terminal suitable for spinners and styling.
func IsInteractive(w io.Writer) bool {
	if _, ok := w.(*Tasks); ok {
		return false
	}
	return colorEnabled(w)
}

func colorEnabled(w io.Writer) bool {
	if t, ok := w.(*Tasks); ok {
		w = t.w
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd())) //nolint:gosec // file descriptors are small on supported platforms
}

func stylize(w io.Writer, s string, style *lipgloss.Style) string {
	if s == "" || !colorEnabled(w) {
		return s
	}
	return style.Render(s)
}

// Bold returns s in bold when w is a color-capable terminal.
func Bold(w io.Writer, s string) string {
	return stylize(w, s, &boldStyle)
}

// Muted returns s in faint text when w is a color-capable terminal.
func Muted(w io.Writer, s string) string {
	return stylize(w, s, &mutedStyle)
}

// Link styles URLs and other copy targets (bold, cyan, underlined).
func Link(w io.Writer, s string) string {
	return stylize(w, s, &linkStyle)
}

func Hyperlink(w io.Writer, url string) string {
	styled := Link(w, url)
	if !colorEnabled(w) || !hyperlinksSupported() {
		return styled
	}
	return osc8(url, styled)
}

func osc8(url, text string) string {
	for i := range len(url) {
		if url[i] < 0x20 || url[i] > 0x7e {
			return text
		}
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

func hyperlinksSupported() bool {
	if force, ok := os.LookupEnv("FORCE_HYPERLINK"); ok {
		return force != "0" && force != ""
	}
	if os.Getenv("TMUX") != "" || strings.HasPrefix(os.Getenv("TERM"), "screen") {
		return false
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "vscode", "ghostty", "Hyper", "Tabby", "rio":
		return true
	}
	if os.Getenv("WT_SESSION") != "" || os.Getenv("KONSOLE_VERSION") != "" || os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	if v, err := strconv.Atoi(os.Getenv("VTE_VERSION")); err == nil && v >= 5000 {
		return true
	}
	switch os.Getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty", "alacritty", "foot", "foot-extra", "wezterm":
		return true
	}
	return false
}

// Error styles a failure line (bold red, with a leading cross).
func Error(w io.Writer, s string) string {
	msg := strings.TrimSpace(s)
	if msg == "" {
		return ""
	}
	return stylize(w, "✗ "+msg, &errorStyle)
}

package term

import (
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// RumptyCloud brand colors. lipgloss converts them to the nearest color on
// terminals without true-color support.
var (
	skyBlue     = lipgloss.Color("#59C2FF")
	emerald     = lipgloss.Color("#4FD99A")
	brandOrange = lipgloss.Color("#FF6B2C")
)

var (
	accentStyle  = lipgloss.NewStyle().Foreground(skyBlue)
	headerStyle  = lipgloss.NewStyle().Bold(true).Foreground(skyBlue)
	successStyle = lipgloss.NewStyle().Bold(true).Foreground(emerald)
	greenStyle   = lipgloss.NewStyle().Foreground(emerald)
	yellowStyle  = lipgloss.NewStyle().Foreground(brandOrange)
	warningStyle = lipgloss.NewStyle().Bold(true).Foreground(brandOrange)
	redStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	addedStyle   = greenStyle.TabWidth(lipgloss.NoTabConversion)
	removedStyle = redStyle.TabWidth(lipgloss.NoTabConversion)
)

// Accent returns s in the RumptyCloud sky blue when w is a color-capable terminal.
func Accent(w io.Writer, s string) string {
	return stylize(w, s, &accentStyle)
}

func Added(w io.Writer, s string) string {
	return stylize(w, s, &addedStyle)
}

func Removed(w io.Writer, s string) string {
	return stylize(w, s, &removedStyle)
}

// Success returns a green "✓ s" line on terminals and plain s elsewhere.
func Success(w io.Writer, s string) string {
	if !colorEnabled(w) {
		return s
	}
	return successStyle.Render("✓ " + s)
}

// StatusBadge prefixes a resource status with a colored symbol on terminals,
// for example "● running". Piped output keeps the plain status.
func StatusBadge(w io.Writer, status string) string {
	status = strings.TrimSpace(status)
	if status == "" || !colorEnabled(w) {
		return status
	}
	return statusBadge(status)
}

type statusTone struct {
	symbol string
	style  *lipgloss.Style
}

var (
	greenTone   = statusTone{symbol: "●", style: &greenStyle}
	mutedTone   = statusTone{symbol: "○", style: &mutedStyle}
	redTone     = statusTone{symbol: "✗", style: &redStyle}
	pendingTone = statusTone{symbol: "◐", style: &yellowStyle}
)

var (
	greenStatuses = []string{"running", "ready", "active", "healthy", "live", "succeeded", "available", "in-use", "verified", "issued"}
	mutedStatuses = []string{"stopped", "offline", "inactive", "suspended"}
	redStatuses   = []string{"failed", "error", "unhealthy", "unreachable"}
)

var statusesByTone = map[statusTone][]string{
	greenTone: greenStatuses,
	mutedTone: mutedStatuses,
	redTone:   redStatuses,
}

var statusTones = statusToneMap(statusesByTone)

func statusToneMap(byTone map[statusTone][]string) map[string]statusTone {
	tones := make(map[string]statusTone)
	for tone, names := range byTone {
		for _, name := range names {
			tones[name] = tone
		}
	}
	return tones
}

func statusBadge(status string) string {
	tone, ok := statusTones[strings.ToLower(status)]
	if !ok {
		tone = pendingTone
	}
	return tone.style.Render(tone.symbol + " " + status)
}

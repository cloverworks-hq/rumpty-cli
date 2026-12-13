package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	noDetails        = "—"
	maxResourceWidth = 32
	maxDetailsWidth  = 40
)

var outcomeSuffixes = []string{".requested", ".success", ".failed"}

func Details(e *api.AuditLogEntry) string {
	var parts []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	if isFailed(e) {
		add(metaValue(e, "reason"))
	}
	add(metaValue(e, "image"))
	add(metaValue(e, "plan"))
	add(metaValue(e, "engine") + " " + metaValue(e, "version"))
	if size := metaValue(e, "size_gib"); size != "" {
		add(size + " GiB")
	}
	add(metaValue(e, "zone"))
	if len(parts) == 0 {
		return noDetails
	}
	return strings.Join(parts, " · ")
}

func Via(e *api.AuditLogEntry) string {
	ua := strings.TrimSpace(e.UserAgent)
	switch {
	case e.ActorType == "system" || e.Actor == "system":
		return "system"
	case e.ActorType == "api_key":
		return "api key"
	case strings.HasPrefix(ua, "rumpty-cli"):
		return "cli"
	case strings.HasPrefix(ua, "Mozilla/"):
		return "console"
	}
	return "api"
}

func Outcome(e *api.AuditLogEntry) string {
	switch {
	case isFailed(e):
		return "failed"
	case strings.HasSuffix(e.Action, ".requested"),
		strings.HasSuffix(e.Action, ".success") && strings.HasPrefix(strings.TrimSpace(e.Description), "Requested "):
		return "requested"
	case e.Status == "successful":
		return "succeeded"
	}
	return e.Status
}

func headerZone(entries []api.AuditLogEntry) string {
	for i := range entries {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(entries[i].CreatedAt)); err == nil {
			return t.Local().Format("MST")
		}
	}
	return time.Now().Format("MST")
}

func rowTime(value, zone string) string {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return value
	}
	t = t.Local()
	if z := t.Format("MST"); z != zone {
		return t.Format("2006-01-02 15:04") + " " + z
	}
	return t.Format("2006-01-02 15:04")
}

func isFailed(e *api.AuditLogEntry) bool {
	return e.Status == "failed" || strings.HasSuffix(e.Action, ".failed")
}

func actionText(action string) string {
	for _, suffix := range outcomeSuffixes {
		if trimmed, ok := strings.CutSuffix(action, suffix); ok && trimmed != "" {
			return trimmed
		}
	}
	return action
}

func metaValue(e *api.AuditLogEntry, key string) string {
	switch v := e.Metadata[key].(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

func formatTime(value, layout string) string {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return value
	}
	return t.Local().Format(layout)
}

func resourceText(e *api.AuditLogEntry) string {
	name := strings.TrimSpace(e.ResourceName)
	if name == noDetails {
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
	return term.StatusBadge(w, Outcome(e))
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

package audit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func Get(ctx context.Context, rt *app.Runtime, uid string, trail bool, format term.OutputFormat) error {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return config.NewUsageError("give the UID of an audit log entry")
	}
	workspace := ""
	if trail {
		workspace = strings.TrimSpace(rt.Config.Workspace)
	}

	spin := term.StartLoading(rt.ErrOut(), "Loading audit log entry")
	e, err := rt.API().GetAuditLog(ctx, workspace, uid)
	spin.Stop()
	if err != nil {
		var apiErr *api.Error
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return fmt.Errorf("audit entry %s not found", uid)
		}
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, e)
	}

	field := func(label, value string) {
		if value = strings.TrimSpace(value); value == "" {
			value = "-"
		}
		fmt.Fprintf(w, "%-16s%s\n", label+":", value)
	}
	httpStatus := ""
	if e.StatusCode != 0 {
		httpStatus = strconv.Itoa(e.StatusCode)
	}
	field("UID", e.UID)
	field("Time", formatTime(e.CreatedAt, "2006-01-02 15:04:05 MST"))
	field("Action", e.Action)
	field("Status", statusText(w, e))
	field("Description", e.Description)
	field("Actor", e.Actor)
	field("Actor type", e.ActorType)
	field("Via", Via(e))
	field("Resource", resourceText(e))
	field("Resource UID", e.ResourceUID)
	field("Category", e.Category)
	field("Severity", e.Severity)
	field("IP address", e.IPAddress)
	field("User agent", e.UserAgent)
	field("HTTP status", httpStatus)
	field("User UID", e.UserUID)
	field("Workspace UID", e.WorkspaceUID)

	if len(e.Metadata) == 0 {
		field("Metadata", "")
		return nil
	}
	fmt.Fprintln(w, "Metadata:")
	keys := make([]string, 0, len(e.Metadata))
	for k := range e.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  %-14s%s\n", k+":", metaValue(e, k))
	}
	return nil
}

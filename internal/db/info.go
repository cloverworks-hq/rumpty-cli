package db

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

// infoOutput is the JSON shape of rumpty db info. Credentials are only
// present when --show-password is set.
type infoOutput struct {
	Database    api.Database             `json:"database"`
	Credentials *api.DatabaseCredentials `json:"credentials,omitempty"`
}

// Info shows one database, found by name, slug or uid. The password and the
// connection strings, which embed it, are only included when showPassword is
// set.
func Info(ctx context.Context, rt *app.Runtime, ref string, showPassword bool, format term.OutputFormat) error {
	spin := term.StartLoading(out(rt), "Finding "+strings.TrimSpace(ref))
	defer spin.Stop()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	database, err := rt.API().GetDatabase(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("get database %s: %w", target.Slug, err)
	}

	var creds *api.DatabaseCredentials
	if showPassword {
		spin.Update("Fetching credentials for " + target.Slug)
		c, err := rt.API().GetDatabaseCredentials(ctx, workspace, target.UID)
		if err != nil {
			return fmt.Errorf("get credentials for %s: %w", target.Slug, err)
		}
		creds = &c
	}
	spin.Stop()

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, infoOutput{Database: database, Credentials: creds})
	}

	field := func(label, value string) {
		fmt.Fprintf(w, "%-14s%s\n", label+":", value)
	}
	name := term.Bold(w, database.Slug)
	if n := strings.TrimSpace(database.Name); n != "" && n != database.Slug {
		name = n + " (" + name + ")"
	}
	field("Name", name)
	field("UID", database.UID)
	field("Status", term.StatusBadge(w, statusLabel(&database)))
	field("Engine", engineLabel(&database))
	field("Plan", orDash(database.PlanSlug))
	field("Size", dbSize(&database))
	field("Zone", orDash(vm.ZoneLabel(database.ZoneSlug)))
	field("Endpoint", orDash(dbEndpoint(&database)))
	field("Public", yesNo(database.PublicAccess))

	fmt.Fprintln(w)
	if creds == nil {
		fmt.Fprintln(w, term.Muted(w, "Password and connection strings are hidden. Rerun with --show-password."))
		return nil
	}
	field("Username", creds.Username)
	field("Password", creds.Password)
	field("Public URL", orDash(creds.ConnectionString))
	field("Internal URL", orDash(creds.InternalConnectionString))
	field("CA cert", caCertLabel(creds.CACertificate))
	return nil
}

// statusLabel prefers the friendlier display status.
func statusLabel(d *api.Database) string {
	if s := strings.TrimSpace(d.DisplayStatus); s != "" {
		return s
	}
	return d.Status
}

func engineLabel(d *api.Database) string {
	engine := strings.TrimSpace(d.Engine)
	if engine == "" {
		return "—"
	}
	if v := strings.TrimSpace(d.Version); v != "" {
		return engine + " " + v
	}
	return engine
}

// dbSize reads like "1 vCPU · 1GiB · 10GiB storage".
func dbSize(d *api.Database) string {
	var parts []string
	if d.VCPU > 0 {
		parts = append(parts, fmt.Sprintf("%d vCPU", d.VCPU))
	}
	if d.MemoryMiB > 0 {
		parts = append(parts, formatMemory(d.MemoryMiB))
	}
	if d.StorageGiB > 0 {
		parts = append(parts, fmt.Sprintf("%dGiB storage", d.StorageGiB))
	}
	return strings.Join(parts, " · ")
}

func formatMemory(miB int) string {
	if miB >= 1024 {
		return fmt.Sprintf("%gGiB", float64(miB)/1024)
	}
	return fmt.Sprintf("%dMiB", miB)
}

func dbEndpoint(d *api.Database) string {
	if strings.TrimSpace(d.Host) == "" {
		return ""
	}
	if d.Port == 0 {
		return d.Host
	}
	return fmt.Sprintf("%s:%d", d.Host, d.Port)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func caCertLabel(pem string) string {
	if strings.TrimSpace(pem) == "" {
		return "—"
	}
	return "included"
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func out(rt *app.Runtime) io.Writer {
	if rt.Streams.Out != nil {
		return rt.Streams.Out
	}
	return os.Stdout
}

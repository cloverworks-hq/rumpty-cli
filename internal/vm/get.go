package vm

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type vmDetailOutput struct {
	api.VMDetail
	Apps []api.VMApp `json:"apps"`
}

// Get shows one VM, found by name, slug or uid, with its exposed apps.
func Get(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading "+strings.TrimSpace(ref))
	defer spin.Stop()
	found, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	detail, err := rt.API().GetVM(ctx, workspace, found.UID)
	if err != nil {
		return fmt.Errorf("get vm %s: %w", found.Slug, err)
	}
	apps, err := rt.API().ListVMApps(ctx, workspace, found.UID)
	if err != nil {
		return fmt.Errorf("list exposed apps for %s: %w", found.Slug, err)
	}
	spin.Stop()

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, vmDetailOutput{VMDetail: detail, Apps: apps})
	}

	field := func(label, value string) {
		fmt.Fprintf(w, "%-12s%s\n", label+":", value)
	}
	v := &detail.VM
	name := term.Bold(w, v.Slug)
	if n := strings.TrimSpace(v.Name); n != "" && n != v.Slug {
		name = n + " (" + name + ")"
	}
	field("Name", name)
	field("UID", v.UID)
	field("Status", term.StatusBadge(w, displayStatus(v)))
	field("Spec", orDash(detailSpec(v)))
	field("Zone", orDash(ZoneLabel(v.ZoneSlug)))
	field("Private IP", orDash(detail.PrivateIP))
	field("SSH", fmt.Sprintf("rumpty ssh %s --ws %s (user %s)", v.Slug, workspace, orDefault(detail.GuestUsername, "root")))
	field("Ports", openPorts(v, apps))
	if s := strings.TrimSpace(v.AppURL); s != "" {
		field("App URL", term.Link(w, s))
	}
	if detail.Usage != nil && detail.Usage.TotalBytes > 0 {
		use := fmt.Sprintf("%.0f%% of %s", detail.Usage.UsedPercent, term.Bytes(byteCount(detail.Usage.TotalBytes)))
		if detail.Usage.Stale {
			use += " (last reported " + orDash(detail.Usage.SampledAt) + ")"
		}
		field("Disk use", use)
	}
	if len(detail.SSHKeys) > 0 {
		names := make([]string, 0, len(detail.SSHKeys))
		for _, k := range detail.SSHKeys {
			names = append(names, orDefault(k.Name, k.UID))
		}
		field("SSH keys", strings.Join(names, ", "))
	}
	if detail.ExpiresAt != nil && *detail.ExpiresAt != "" {
		field("Expires", *detail.ExpiresAt)
	}
	field("Created", orDash(detail.CreatedAt))

	fmt.Fprintln(w)
	if len(apps) == 0 {
		fmt.Fprintln(w, term.Muted(w, fmt.Sprintf("No exposed apps. Expose one with: rumpty expose %s --ws %s --port <port>", v.Slug, workspace)))
		return nil
	}
	table := term.NewTable(w, "APP", "PORT", "STATUS", "URL")
	for i := range apps {
		table.Row(term.Bold(w, appName(&apps[i])), fmt.Sprintf("%d", apps[i].Port), term.StatusBadge(w, appStatus(&apps[i])), term.Link(w, appURL(&apps[i])))
	}
	return table.Render()
}

// detailSpec is the plan, size and OS, e.g.
// "micro · 1 vCPU · 1GiB · 20GiB disk · Ubuntu 26.04 LTS".
func detailSpec(v *api.VM) string {
	var parts []string
	add := func(s string) {
		if strings.TrimSpace(s) != "" {
			parts = append(parts, s)
		}
	}
	add(v.PlanSlug)
	if v.VCPU > 0 {
		add(fmt.Sprintf("%d vCPU", v.VCPU))
	}
	add(formatMemory(v.MemoryMiB))
	if v.DiskGiB > 0 {
		add(fmt.Sprintf("%dGiB disk", v.DiskGiB))
	}
	add(formatOS(v))
	return strings.Join(parts, " · ")
}

// openPorts matches vm ls (22, 8080 and the app port) plus every exposed
// app's port.
func openPorts(v *api.VM, apps []api.VMApp) string {
	seen := map[int]bool{}
	var ports []string
	add := func(p int) {
		if p > 0 && !seen[p] {
			seen[p] = true
			ports = append(ports, fmt.Sprint(p))
		}
	}
	add(22)
	add(8080)
	add(v.AppPort)
	for i := range apps {
		add(apps[i].Port)
	}
	return strings.Join(ports, ", ")
}

// byteCount converts a size reported by the API as unsigned to the int64 that
// term.Bytes takes, capping it at the largest value an int64 holds.
func byteCount(b uint64) int64 {
	if b > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(b)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

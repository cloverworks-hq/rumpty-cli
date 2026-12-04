package volume

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

// List prints the workspace's volumes and what each is attached to.
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Loading volumes")
	volumes, err := rt.API().ListVolumes(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, volumes)
	}
	if len(volumes) == 0 {
		fmt.Fprintln(w, "No volumes.")
		return nil
	}

	table := term.NewTable(w, "NAME", "STATUS", "SIZE", "ZONE", "ATTACHED TO")
	for i := range volumes {
		v := &volumes[i]
		table.Row(v.Name, term.StatusBadge(w, v.Status), fmt.Sprintf("%d GiB", v.SizeGiB), vm.ZoneLabel(v.ZoneSlug), dash(attachedTo(v)))
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(volumes), "volume", "volumes"))
	return nil
}

// Get prints one volume's details.
func Get(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Finding volume")
	volumes, err := rt.API().ListVolumes(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}
	target, err := findVolume(volumes, ref, workspace)
	if err != nil {
		return err
	}

	spin = term.StartLoading(rt.ErrOut(), "Loading "+target.Name)
	v, err := rt.API().GetVolume(ctx, workspace, target.UID)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, v)
	}

	field := func(label, value string) {
		fmt.Fprintf(w, "%-14s%s\n", label+":", dash(value))
	}
	field("Name", v.Name)
	field("Slug", v.Slug)
	field("UID", v.UID)
	field("Description", v.Description)
	field("Status", v.Status)
	field("Zone", vm.ZoneLabel(v.ZoneSlug))
	field("Size", fmt.Sprintf("%d GiB", v.SizeGiB))
	field("Filesystem", v.Filesystem)
	field("Formatted", yesNo(v.Formatted))
	field("Attached to", attachedTo(&v))
	field("Device", v.DeviceName)
	field("Mount path", v.MountPath)
	field("Usage", formatUsage(v.Usage))
	field("Created", v.CreatedAt)
	field("Attached at", v.AttachedAt)
	field("Detached at", v.DetachedAt)
	if v.LastFailure != "" {
		field("Last failure", v.LastFailure)
	}
	return nil
}

// attachedTo names the VM a volume is on. The API leaves the name out when it
// cannot find the VM, so fall back to the uid.
func attachedTo(v *api.Volume) string {
	if v.VmName != "" {
		return v.VmName
	}
	return v.VmUID
}

func formatUsage(u *api.VolumeUsage) string {
	if u == nil {
		return ""
	}
	s := fmt.Sprintf("%s of %s (%.1f%%)", term.Bytes(u.UsedBytes), term.Bytes(u.TotalBytes), u.UsedPercent)
	if u.Stale {
		s += ", stale"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

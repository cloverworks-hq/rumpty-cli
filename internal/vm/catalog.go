package vm

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Plans lists the VM plans that can be created now.
func Plans(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading plans")
	plans, err := rt.API().ListPlans(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	available := make([]api.Plan, 0, len(plans))
	for i := range plans {
		if plans[i].Available {
			available = append(available, plans[i])
		}
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, available)
	}
	if len(available) == 0 {
		fmt.Fprintln(w, "No plans are available right now.")
		return nil
	}
	table := term.NewTable(w, "PLAN", "VCPU", "MEMORY", "DISK", "PRICE")
	for i := range available {
		p := &available[i]
		table.Row(term.Bold(w, p.Slug), fmt.Sprint(p.VCPU), formatMemory(p.MemoryMiB), fmt.Sprintf("%dGiB", p.DiskGiB), formatPlanPrice(p))
	}
	return table.Render()
}

// Images lists the OS images VMs can boot from.
func Images(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading images")
	images, err := rt.API().ListImages(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	enabled := make([]api.Image, 0, len(images))
	for i := range images {
		if images[i].Enabled {
			enabled = append(enabled, images[i])
		}
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, enabled)
	}
	if len(enabled) == 0 {
		fmt.Fprintln(w, "No images are available right now.")
		return nil
	}
	table := term.NewTable(w, "IMAGE", "NAME", "ARCH")
	for i := range enabled {
		table.Row(term.Bold(w, enabled[i].Slug), enabled[i].Name, enabled[i].Architecture)
	}
	return table.Render()
}

// Zones lists the zones VMs can be created in.
func Zones(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading zones")
	zones, err := rt.API().ListZones(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, zones)
	}
	if len(zones) == 0 {
		fmt.Fprintln(w, "No zones are available right now.")
		return nil
	}
	table := term.NewTable(w, "ZONE", "NAME", "STATUS", "DEFAULT")
	for i := range zones {
		z := &zones[i]
		def := ""
		if z.Default {
			def = "yes"
		}
		table.Row(term.Bold(w, z.Slug), z.Name, z.Status, def)
	}
	return table.Render()
}

func formatPlanPrice(p *api.Plan) string {
	if p.MonthlyPriceCents == 0 && p.HourlyPriceMicros == 0 {
		if p.Kind == "ephemeral" && p.DefaultRuntimeMin > 0 {
			return fmt.Sprintf("free, deleted after %s", formatRuntime(p.DefaultRuntimeMin))
		}
		return "free"
	}
	if p.MonthlyPriceCents == 0 {
		return fmt.Sprintf("%s%.4f/hr", currencySymbol(p.Currency), float64(p.HourlyPriceMicros)/1e6)
	}
	return fmt.Sprintf("%s%d.%02d/mo", currencySymbol(p.Currency), p.MonthlyPriceCents/100, p.MonthlyPriceCents%100)
}

func currencySymbol(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || code == "USD" {
		return "$"
	}
	return code + " "
}

func formatRuntime(mins int) string {
	if mins%(24*60) == 0 {
		return term.Plural(mins/(24*60), "day", "days")
	}
	if mins%60 == 0 {
		return term.Plural(mins/60, "hour", "hours")
	}
	return term.Plural(mins, "minute", "minutes")
}

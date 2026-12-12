package db

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Engines are the database engines --engine accepts.
var Engines = []string{"postgres", "mysql", "redis"}

// Plans lists the database plans that are available now, only those of
// engine when it is set.
func Plans(ctx context.Context, rt *app.Runtime, engine string, format term.OutputFormat) error {
	engine, err := normalizeEngine(engine)
	if err != nil {
		return err
	}
	spin := term.StartLoading(rt.ErrOut(), "Loading database plans")
	plans, err := rt.API().ListDatabasePlans(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	available := make([]api.DatabasePlan, 0, len(plans))
	for i := range plans {
		if plans[i].Available && (engine == "" || strings.EqualFold(plans[i].Engine, engine)) {
			available = append(available, plans[i])
		}
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, available)
	}
	if len(available) == 0 {
		fmt.Fprintf(w, "No %sdatabase plans are available right now.\n", enginePrefix(engine))
		return nil
	}
	table := term.NewTable(w, "PLAN", "NAME", "ENGINE", "ZONE", "VCPU", "MEMORY", "STORAGE", "PRICE")
	for i := range available {
		p := &available[i]
		table.Row(term.Bold(w, p.Slug), p.Name, orDash(p.Engine), orDash(p.ZoneSlug), planCPU(p),
			formatMemory(p.MemoryMiB), fmt.Sprintf("%dGiB", p.IncludedDiskGiB), planPrice(p))
	}
	return table.Render()
}

// Versions lists the engine versions databases can be created with, only
// those of engine when it is set.
func Versions(ctx context.Context, rt *app.Runtime, engine string, format term.OutputFormat) error {
	engine, err := normalizeEngine(engine)
	if err != nil {
		return err
	}
	spin := term.StartLoading(rt.ErrOut(), "Loading database versions")
	versions, err := rt.API().ListDatabaseVersions(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	available := make([]api.DatabaseVersion, 0, len(versions))
	for i := range versions {
		if versions[i].Available && (engine == "" || strings.EqualFold(versions[i].Engine, engine)) {
			available = append(available, versions[i])
		}
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, available)
	}
	if len(available) == 0 {
		fmt.Fprintf(w, "No %sdatabase versions are available right now.\n", enginePrefix(engine))
		return nil
	}
	table := term.NewTable(w, "ENGINE", "VERSION", "ARCH")
	for i := range available {
		v := &available[i]
		table.Row(v.Engine, term.Bold(w, v.Version), orDash(v.Architecture))
	}
	return table.Render()
}

func normalizeEngine(input string) (string, error) {
	engine := strings.ToLower(strings.TrimSpace(input))
	if engine == "postgresql" {
		engine = "postgres"
	}
	if engine == "" {
		return "", nil
	}
	for _, e := range Engines {
		if engine == e {
			return engine, nil
		}
	}
	return "", config.NewUsageError("invalid --engine %q: must be one of %s", input, strings.Join(Engines, ", "))
}

func enginePrefix(engine string) string {
	if engine == "" {
		return ""
	}
	return engine + " "
}

func planPrice(p *api.DatabasePlan) string {
	if p.MonthlyPriceCents <= 0 {
		return "free"
	}
	return term.Amount(p.Currency, float64(p.MonthlyPriceCents)/100) + "/month"
}

// planCPU is the CPU cap. vcpu reads 1 on plans with a fractional allowance,
// so cpu_limit_millis wins when it is set.
func planCPU(p *api.DatabasePlan) string {
	if p.CPULimitMillis > 0 {
		return strconv.FormatFloat(float64(p.CPULimitMillis)/1000, 'f', -1, 64)
	}
	return strconv.Itoa(p.VCPU)
}

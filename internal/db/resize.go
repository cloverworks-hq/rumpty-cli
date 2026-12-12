package db

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	resizePollInterval = 3 * time.Second
	resizePollTimeout  = 20 * time.Minute
)

// Resize moves a database to another plan of the same engine, confirming
// with the user first unless yes is set. Without a terminal it refuses unless
// yes is set. The plan is a slug or a plan name such as "Seed". It waits
// until the resize has finished.
func Resize(ctx context.Context, rt *app.Runtime, ref, planRef string, yes bool) error {
	planRef = strings.TrimSpace(planRef)
	if planRef == "" {
		return config.NewUsageError("--plan is required, for example --plan Seed")
	}

	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer spin.Stop()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	if status := strings.ToLower(target.Status); status != "ready" {
		return fmt.Errorf("database %s is %s; it must be ready to be resized", target.Slug, target.Status)
	}
	plans, err := rt.API().ListDatabasePlans(ctx)
	if err != nil {
		return fmt.Errorf("list database plans: %w", err)
	}
	plan, err := findPlan(plans, &target, planRef)
	if err != nil {
		return err
	}
	if strings.EqualFold(plan.Slug, target.PlanSlug) {
		return fmt.Errorf("database %s is already on the %s plan", target.Slug, plan.Name)
	}
	if plan.IncludedDiskGiB < target.StorageGiB {
		return fmt.Errorf("the %s plan includes %d GiB of storage but %s already has %d GiB; storage only grows, so choose a plan with at least %d GiB",
			plan.Name, plan.IncludedDiskGiB, target.Slug, target.StorageGiB, target.StorageGiB)
	}

	if !yes {
		spin.Stop()
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to resize database %s without confirmation; pass --yes to skip the prompt", target.Slug)
		}
		confirmed, err := term.Confirm(rt.Streams.In, w, fmt.Sprintf(
			"Resize %s from %s to %s (%s)? It restarts briefly, and billing switches to the new rate immediately",
			target.Slug, currentPlanName(plans, &target), plan.Name, planSummary(plan)))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Resizing "+target.Slug)
	} else {
		spin.Update("Resizing " + target.Slug)
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().ResizeDatabase(ctx, workspace, target.UID, plan.Slug, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("resize %s: %w", target.Slug, err)
	}
	if err := waitForResize(ctx, rt, workspace, result.OperationID, target.Slug, spin); err != nil {
		return err
	}
	spin.Stop()

	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Resized %s to %s", target.Slug, plan.Name)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

// findPlan picks the plan to move to. An exact slug wins. Otherwise a plan
// name such as "Seed" is matched among the plans of the database's engine in
// its zone. Only plans of the same engine are ever chosen.
func findPlan(plans []api.DatabasePlan, target *api.Database, ref string) (*api.DatabasePlan, error) {
	var sameEngine []*api.DatabasePlan
	for i := range plans {
		if plans[i].Engine == target.Engine && plans[i].Available {
			sameEngine = append(sameEngine, &plans[i])
		}
	}

	var matches []*api.DatabasePlan
	for _, p := range sameEngine {
		if strings.EqualFold(p.Slug, ref) {
			return p, nil
		}
	}
	for _, p := range sameEngine {
		if strings.EqualFold(p.Name, ref) && p.ZoneSlug == target.ZoneSlug {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no %s database plan %q; plans for %s in %s: %s",
			target.Engine, ref, target.Slug, target.ZoneSlug, planNames(sameEngine, target.ZoneSlug))
	default:
		slugs := make([]string, len(matches))
		for i, m := range matches {
			slugs[i] = m.Slug
		}
		return nil, fmt.Errorf("several plans are called %q: %s; use the slug", ref, strings.Join(slugs, ", "))
	}
}

func planNames(plans []*api.DatabasePlan, zone string) string {
	var names []string
	for _, p := range plans {
		if p.ZoneSlug == zone {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 {
		return "none"
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func currentPlanName(plans []api.DatabasePlan, target *api.Database) string {
	for i := range plans {
		if strings.EqualFold(plans[i].Slug, target.PlanSlug) {
			return plans[i].Name
		}
	}
	if target.PlanSlug != "" {
		return target.PlanSlug
	}
	return "its current plan"
}

func planSummary(p *api.DatabasePlan) string {
	price := "free"
	if p.MonthlyPriceCents > 0 {
		price = term.Amount(p.Currency, float64(p.MonthlyPriceCents)/100) + "/month"
	}
	return fmt.Sprintf("%s, %s, %d GiB storage, %s", term.Plural(p.VCPU, "vCPU", "vCPUs"), memory(p.MemoryMiB), p.IncludedDiskGiB, price)
}

func memory(mib int) string {
	if mib >= 1024 && mib%1024 == 0 {
		return fmt.Sprintf("%d GiB memory", mib/1024)
	}
	return fmt.Sprintf("%d MiB memory", mib)
}

func waitForResize(ctx context.Context, rt *app.Runtime, workspace, operationID, slug string, spin *term.Spinner) error {
	spin.Update("Waiting for " + slug + " to finish resizing")
	still := app.StillRunning{What: slug + " is still resizing", Check: "rumpty db info " + slug}
	err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		_, err := api.WaitOperation(ctx, rt.API(), workspace, operationID, api.WaitOptions{Interval: resizePollInterval, Timeout: resizePollTimeout})
		return err
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, api.ErrOperationTimeout):
		return fmt.Errorf("timed out waiting for %s to resize; check it with: rumpty db info %s", slug, slug)
	case errors.Is(err, api.ErrOperationFailed):
		return fmt.Errorf("resize of %s failed; check it with: rumpty db info %s", slug, slug)
	case ctx.Err() != nil:
		return err
	}
	return fmt.Errorf("check the resize of %s: %w", slug, err)
}

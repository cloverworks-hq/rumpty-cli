package vm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Resize moves a VM to another compute plan and waits until it is done. It
// asks first unless yes is set, and without a terminal it refuses unless yes
// is set. The plan is a slug from `rumpty plans` or a plan name.
func Resize(ctx context.Context, rt *app.Runtime, ref, planRef string, yes bool) error {
	planRef = strings.TrimSpace(planRef)
	if planRef == "" {
		return config.NewUsageError("--plan is required; run `rumpty plans` to see them")
	}
	if !yes && !rt.Streams.InputIsTerminal() {
		return fmt.Errorf("refusing to resize a VM without confirmation; pass --yes to skip the prompt")
	}

	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer func() { spin.Stop() }()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	status := strings.ToLower(strings.TrimSpace(target.Status))
	if status == "" {
		status = vmDisplayStatus(&target)
	}
	if status != api.VMStatusRunning && status != api.VMStatusStopped {
		return fmt.Errorf("VM %s is %s; it must be running or stopped to be resized", target.Slug, orDash(status))
	}
	plans, err := rt.API().ListPlans(ctx)
	if err != nil {
		return fmt.Errorf("list plans: %w", err)
	}
	plan, err := findResizePlan(plans, &target, planRef)
	if err != nil {
		return err
	}
	if err := checkResize(&target, plan); err != nil {
		return err
	}

	if !yes {
		spin.Stop()
		confirmed, err := term.Confirm(rt.Streams.In, w, resizePrompt(&target, plans, plan))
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
	result, err := rt.API().ResizeVM(ctx, workspace, target.UID, plan.Slug, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("resize %s: %w", target.Slug, err)
	}
	opID := strings.TrimSpace(result.OperationID)
	if opID == "" {
		return fmt.Errorf("resize %s: response did not include an operation ID", target.Slug)
	}
	wait := operationWait{
		timeout: fmt.Errorf("timed out waiting for %s to resize (operation %s); check it with: rumpty vm get %s", target.Slug, opID, target.Slug),
		failed:  fmt.Errorf("resize of %s failed (operation %s); check it with: rumpty vm get %s", target.Slug, opID, target.Slug),
		maxWait: lifecyclePollTimeout,
		still: app.StillRunning{
			What:  fmt.Sprintf("%s is still resizing to %s", target.Slug, plan.Slug),
			Check: "rumpty vm get " + target.Slug,
		},
	}
	if result.Status.Failed() {
		return wait.failed
	}
	if !result.Status.Succeeded() {
		spin.Update("Waiting for " + target.Slug + " to finish resizing")
		if err := waitForOperation(ctx, rt, opID, wait, spin); err != nil {
			return err
		}
	}
	spin.Stop()

	msg := fmt.Sprintf("Resized %s to %s", target.Slug, plan.Slug)
	if status == api.VMStatusStopped {
		msg += "; it gets the new size on its next start"
	}
	out := rt.Streams.Out
	fmt.Fprintln(out, term.Success(out, msg+term.Muted(out, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

// findResizePlan picks the plan in the VM's zone by slug, or by name among
// the plans of the VM's kind, case-insensitively.
func findResizePlan(plans []api.Plan, target *api.VM, ref string) (*api.Plan, error) {
	var inZone []*api.Plan
	elsewhere := false
	for i := range plans {
		p := &plans[i]
		if target.ZoneSlug != "" && p.ZoneSlug != "" && p.ZoneSlug != target.ZoneSlug {
			if strings.EqualFold(p.Slug, ref) || strings.EqualFold(p.Name, ref) {
				elsewhere = true
			}
			continue
		}
		inZone = append(inZone, p)
	}

	var matches []*api.Plan
	for _, p := range inZone {
		if strings.EqualFold(p.Slug, ref) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 0 {
		for _, p := range inZone {
			if strings.EqualFold(p.Name, ref) && (target.Kind == "" || p.Kind == "" || strings.EqualFold(p.Kind, target.Kind)) {
				matches = append(matches, p)
			}
		}
	}
	switch len(matches) {
	case 0:
		if elsewhere {
			return nil, fmt.Errorf("the %s plan is not offered in %s's zone (%s); run `rumpty plans` to see the plans", ref, target.Slug, target.ZoneSlug)
		}
		return nil, fmt.Errorf("no plan %q; run `rumpty plans` to see the plans", ref)
	case 1:
	default:
		slugs := make([]string, len(matches))
		for i, m := range matches {
			slugs[i] = m.Slug
		}
		return nil, fmt.Errorf("several plans are called %q: %s; use the slug", ref, strings.Join(slugs, ", "))
	}
	if !matches[0].Available {
		return nil, fmt.Errorf("the %s plan is not available right now; run `rumpty plans` to see the plans", matches[0].Slug)
	}
	return matches[0], nil
}

// checkResize catches the moves the API refuses, so the user hears why before
// being asked to confirm.
func checkResize(target *api.VM, plan *api.Plan) error {
	if strings.EqualFold(plan.Slug, target.PlanSlug) {
		return fmt.Errorf("VM %s is already on the %s plan", target.Slug, plan.Slug)
	}
	if target.DiskGiB > 0 && plan.DiskGiB < target.DiskGiB {
		return fmt.Errorf("the %s plan includes a %dGiB disk but %s already has %dGiB; disks can only grow, so choose a plan with at least %dGiB",
			plan.Slug, plan.DiskGiB, target.Slug, target.DiskGiB, target.DiskGiB)
	}
	vmKind, planKind := strings.ToLower(strings.TrimSpace(target.Kind)), strings.ToLower(strings.TrimSpace(plan.Kind))
	if vmKind != "" && planKind != "" && vmKind != planKind {
		return fmt.Errorf("%s is a %s VM and %s is a %s plan; a VM can only move to a plan of its own kind", target.Slug, vmKind, plan.Slug, planKind)
	}
	return nil
}

func resizePrompt(target *api.VM, plans []api.Plan, plan *api.Plan) string {
	from := target.PlanSlug
	if from == "" {
		from = "its current plan"
	}
	for i := range plans {
		if strings.EqualFold(plans[i].Slug, target.PlanSlug) {
			from = fmt.Sprintf("%s (%s)", plans[i].Slug, planSummary(&plans[i]))
			break
		}
	}
	effect := "It restarts"
	if strings.EqualFold(target.Status, api.VMStatusStopped) || (target.Status == "" && vmDisplayStatus(target) == api.VMStatusStopped) {
		effect = "It gets the new size on its next start"
	}
	return fmt.Sprintf("Resize %s from %s to %s (%s)? %s, and billing switches to the new plan's rate straight away",
		target.Slug, from, plan.Slug, planSummary(plan), effect)
}

func planSummary(p *api.Plan) string {
	return fmt.Sprintf("%s, %s, %dGiB disk, %s", term.Plural(p.VCPU, "vCPU", "vCPUs"), formatMemory(p.MemoryMiB), p.DiskGiB, formatPlanPrice(p))
}

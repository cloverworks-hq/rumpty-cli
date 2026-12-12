package vm

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type lifecycleFunc func(ctx context.Context, workspace, vmUID, idempotency string) (api.VMOperationResult, error)

func Start(ctx context.Context, rt *app.Runtime, ref string) error {
	return runLifecycle(ctx, rt, ref, actionStart, rt.API().StartVM, nil)
}

func Stop(ctx context.Context, rt *app.Runtime, ref string) error {
	return runLifecycle(ctx, rt, ref, actionStop, rt.API().StopVM, nil)
}

func Reboot(ctx context.Context, rt *app.Runtime, ref string) error {
	return runLifecycle(ctx, rt, ref, actionReboot, rt.API().RebootVM, nil)
}

// Delete deletes a VM. Unless yes is set it asks for the VM's name first, and
// refuses when there is no terminal to ask on.
func Delete(ctx context.Context, rt *app.Runtime, ref string, yes bool) error {
	var confirm func(*api.VM) error
	if !yes {
		confirm = func(target *api.VM) error { return confirmDelete(rt, target) }
	}
	return runLifecycle(ctx, rt, ref, actionDelete, rt.API().DeleteVM, confirm)
}

func confirmDelete(rt *app.Runtime, target *api.VM) error {
	if !rt.Streams.InputIsTerminal() {
		return fmt.Errorf("refusing to delete VM %s without confirmation; pass --yes to skip the prompt", target.Slug)
	}
	return confirmTypedName(rt.Streams.In, rt.ErrOut(), target.Slug)
}

func confirmTypedName(in io.Reader, w io.Writer, slug string) error {
	fmt.Fprintln(w, term.Bold(w, fmt.Sprintf("This deletes %s and everything on its disk. It can't be undone.", slug)))
	answer, err := term.Line(in, w, fmt.Sprintf("Type %s to confirm", slug), "")
	if err != nil {
		return err
	}
	if answer == "" {
		return fmt.Errorf("no name entered; VM %s not deleted", slug)
	}
	if answer != slug {
		return fmt.Errorf("%q doesn't match %s; VM not deleted", answer, slug)
	}
	return nil
}

func runLifecycle(ctx context.Context, rt *app.Runtime, ref, action string, fn lifecycleFunc, confirm func(*api.VM) error) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+ref)
	defer func() { spin.Stop() }()

	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}

	if action == actionReboot && vmDisplayStatus(&target) != api.VMStatusRunning {
		return fmt.Errorf("%s is %s; start it with: rumpty vm start %s", target.Slug, vmDisplayStatus(&target), target.Slug)
	}
	if action != actionReboot && vmHasTargetStatus(action, &target) {
		spin.Stop()
		fmt.Fprintln(w, term.Muted(w, fmt.Sprintf("%s is already %s", target.Slug, vmDisplayStatus(&target))))
		return nil
	}

	if confirm != nil {
		spin.Stop()
		if err := confirm(&target); err != nil {
			return err
		}
		spin = term.StartSpinner(w, actionLabel(action, target.Slug))
	} else {
		spin.Update(actionLabel(action, target.Slug))
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := fn(ctx, workspace, target.UID, api.NewIdempotencyKey())
	if err != nil {
		return err
	}

	if action == actionReboot && strings.TrimSpace(result.OperationID) == "" {
		spin.Stop()
		fmt.Fprintln(w, term.Success(w, "Reboot requested for "+target.Slug))
		return nil
	}
	if err := WaitForLifecycle(ctx, rt, &target, action, result.OperationID, spin); err != nil {
		return err
	}
	spin.Stop()

	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("%s %s", doneLabel(action, target.Slug), term.Muted(w, "("+term.Elapsed(time.Since(started))+")"))))
	return nil
}

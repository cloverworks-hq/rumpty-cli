package vm

import (
	"context"
	"fmt"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
)

type completion int

const (
	untilStatus completion = iota
	untilCreated
	untilGone
)

type lifecycleAction struct {
	name      string
	progress  string
	wait      string
	done      string
	requested string
	still     string
	target    string
	mustBe    string
	waitFor   completion
}

var (
	actionCreate = &lifecycleAction{
		name:     "create",
		progress: "Creating %s",
		wait:     "Waiting for %s to start",
		done:     "Created %s",
		still:    "VM %s is still being created",
		waitFor:  untilCreated,
	}
	actionStart = &lifecycleAction{
		name:     "start",
		progress: "Starting %s",
		wait:     "Waiting for %s to start",
		done:     "Started %s",
		still:    "%s is still starting",
		target:   api.VMStatusRunning,
	}
	actionStop = &lifecycleAction{
		name:     "stop",
		progress: "Stopping %s",
		wait:     "Waiting for %s to stop",
		done:     "Stopped %s",
		still:    "%s is still stopping",
		target:   api.VMStatusStopped,
	}
	actionReboot = &lifecycleAction{
		name:      "reboot",
		progress:  "Rebooting %s",
		wait:      "Waiting for %s to reboot",
		done:      "Rebooted %s",
		requested: "Reboot requested for %s",
		still:     "%s is still rebooting",
		target:    api.VMStatusRunning,
		mustBe:    api.VMStatusRunning,
	}
	actionDelete = &lifecycleAction{
		name:     "delete",
		progress: "Deleting %s",
		wait:     "Waiting for %s to be deleted",
		done:     "Deleted %s",
		still:    "%s is still being deleted",
		waitFor:  untilGone,
	}
)

func (a *lifecycleAction) String() string { return a.name }

func (a *lifecycleAction) progressLabel(slug string) string { return fmt.Sprintf(a.progress, slug) }

func (a *lifecycleAction) waitLabel(slug string) string { return fmt.Sprintf(a.wait, slug) }

func (a *lifecycleAction) doneLabel(slug string) string { return fmt.Sprintf(a.done, slug) }

func (a *lifecycleAction) stillRunning(name string) app.StillRunning {
	return app.StillRunning{What: fmt.Sprintf(a.still, name), Check: "rumpty vm get " + name}
}

func (a *lifecycleAction) subject(vm *api.VM) string {
	if a.waitFor == untilCreated {
		return vm.Name
	}
	return vm.Slug
}

func (a *lifecycleAction) reached(vm *api.VM) bool {
	return a.target != "" && vmDisplayStatus(vm) == a.target
}

func (a *lifecycleAction) alreadyDone(vm *api.VM) bool {
	return a.mustBe == "" && a.reached(vm)
}

func (a *lifecycleAction) checkReady(vm *api.VM) error {
	if a.mustBe == "" {
		return nil
	}
	if status := vmDisplayStatus(vm); status != a.mustBe {
		return fmt.Errorf("%s is %s; start it with: rumpty vm start %s", vm.Slug, status, vm.Slug)
	}
	return nil
}

func (a *lifecycleAction) checkBeforeWait() bool {
	return a.waitFor != untilCreated && a.mustBe == ""
}

func (a *lifecycleAction) finished(ctx context.Context, rt *app.Runtime, workspace string, target *api.VM) (bool, error) {
	switch a.waitFor {
	case untilCreated:
		return createdVMRunning(ctx, rt, workspace, target.UID)
	case untilGone:
		_, err := Find(ctx, rt, target.Slug)
		return isNotFound(err), nil
	default:
		vm, err := Find(ctx, rt, target.Slug)
		if err != nil {
			return false, nil
		}
		return a.reached(&vm), nil
	}
}

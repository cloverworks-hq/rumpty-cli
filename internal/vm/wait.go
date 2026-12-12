package vm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	lifecyclePollInterval = 2 * time.Second
	lifecyclePollTimeout  = 10 * time.Minute
)

const (
	actionCreate = "create"
	actionStart  = "start"
	actionStop   = "stop"
	actionReboot = "reboot"
	actionDelete = "delete"
)

// WaitForLifecycle polls until the action has taken effect, showing progress
// on spin.
func WaitForLifecycle(ctx context.Context, rt *app.Runtime, target *api.VM, action, operationID string, spin *term.Spinner) error {
	name := target.Slug
	if action == actionCreate {
		name = target.Name
	} else {
		if action != actionReboot && lifecycleReached(ctx, rt, target.Slug, action) {
			return nil
		}
		spin.Update(waitLabel(action, name))
	}

	deadline := time.Now().Add(lifecyclePollTimeout)
	ticker := time.NewTicker(lifecyclePollInterval)
	defer ticker.Stop()

	workspace := strings.TrimSpace(rt.Config.Workspace)
	opID := strings.TrimSpace(operationID)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s on %s", action, name)
		}

		checkVM := opID == ""
		if opID != "" {
			op, err := rt.API().GetOperation(ctx, workspace, opID)
			if err != nil {
				return err
			}
			switch strings.ToLower(strings.TrimSpace(op.Status)) {
			case api.OperationFailed:
				return fmt.Errorf("%s failed for %s", action, name)
			case api.OperationSucceeded:
				checkVM = true
			}
		}
		if checkVM {
			if action == actionCreate {
				running, err := createdVMRunning(ctx, rt, workspace, target.UID)
				if err != nil || running {
					return err
				}
			} else if lifecycleReached(ctx, rt, target.Slug, action) {
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func createdVMRunning(ctx context.Context, rt *app.Runtime, workspace, uid string) (bool, error) {
	vms, err := rt.API().ListVMs(ctx, workspace)
	if err != nil {
		return false, err
	}
	for i := range vms {
		if vms[i].UID != uid {
			continue
		}
		switch status := vmDisplayStatus(&vms[i]); status {
		case api.VMStatusRunning:
			return true, nil
		case api.VMStatusFailed, api.VMStatusDeleted, api.VMStatusDeleting:
			return false, fmt.Errorf("VM %s is %s", uid, status)
		}
		break
	}
	return false, nil
}

func lifecycleReached(ctx context.Context, rt *app.Runtime, slug, action string) bool {
	switch action {
	case actionDelete:
		_, err := Find(ctx, rt, slug)
		return err != nil && strings.Contains(err.Error(), "not found")
	default:
		vm, err := Find(ctx, rt, slug)
		if err != nil {
			return false
		}
		return vmHasTargetStatus(action, &vm)
	}
}

func vmHasTargetStatus(action string, vm *api.VM) bool {
	status := vmDisplayStatus(vm)
	switch action {
	case actionStart, actionReboot:
		return status == api.VMStatusRunning
	case actionStop:
		return status == api.VMStatusStopped
	default:
		return false
	}
}

func vmDisplayStatus(vm *api.VM) string {
	if s := strings.TrimSpace(vm.DisplayStatus); s != "" {
		return s
	}
	return strings.TrimSpace(vm.Status)
}

func waitLabel(action, slug string) string {
	switch action {
	case actionCreate, actionStart:
		return fmt.Sprintf("Waiting for %s to start", slug)
	case actionStop:
		return fmt.Sprintf("Waiting for %s to stop", slug)
	case actionReboot:
		return fmt.Sprintf("Waiting for %s to reboot", slug)
	case actionDelete:
		return fmt.Sprintf("Waiting for %s to be deleted", slug)
	default:
		return fmt.Sprintf("Waiting for %s", slug)
	}
}

func actionLabel(action, slug string) string {
	switch action {
	case actionStart:
		return "Starting " + slug
	case actionStop:
		return "Stopping " + slug
	case actionReboot:
		return "Rebooting " + slug
	case actionDelete:
		return "Deleting " + slug
	default:
		return fmt.Sprintf("Running %s on %s", action, slug)
	}
}

func doneLabel(action, slug string) string {
	switch action {
	case actionStart:
		return fmt.Sprintf("Started %s", slug)
	case actionStop:
		return fmt.Sprintf("Stopped %s", slug)
	case actionReboot:
		return fmt.Sprintf("Rebooted %s", slug)
	case actionDelete:
		return fmt.Sprintf("Deleted %s", slug)
	default:
		return fmt.Sprintf("Finished %s for %s", action, slug)
	}
}

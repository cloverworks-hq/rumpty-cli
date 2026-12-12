package vm

import (
	"context"
	"errors"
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

// waitForLifecycle polls until the action has taken effect, showing progress
// on spin.
func waitForLifecycle(ctx context.Context, rt *app.Runtime, target *api.VM, action *lifecycleAction, operationID string, spin *term.Spinner) error {
	name := action.subject(target)
	workspace := strings.TrimSpace(rt.Config.Workspace)
	if action.checkBeforeWait() {
		if done, _ := action.finished(ctx, rt, workspace, target); done {
			return nil
		}
	}
	if action.waitFor != untilCreated {
		spin.Update(action.waitLabel(name))
	}
	return rt.Wait(ctx, spin, action.stillRunning(name), func(ctx context.Context) error {
		return pollLifecycle(ctx, rt, workspace, target, action, operationID)
	})
}

func pollLifecycle(ctx context.Context, rt *app.Runtime, workspace string, target *api.VM, action *lifecycleAction, operationID string) error {
	name := action.subject(target)
	deadline := time.Now().Add(lifecyclePollTimeout)
	ticker := time.NewTicker(lifecyclePollInterval)
	defer ticker.Stop()

	opID := strings.TrimSpace(operationID)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s on %s", action, name)
		}

		settled, err := operationSettled(ctx, rt, workspace, opID)
		if errors.Is(err, api.ErrOperationFailed) {
			return fmt.Errorf("%s failed for %s", action, name)
		}
		if err != nil {
			return err
		}
		if settled {
			done, err := action.finished(ctx, rt, workspace, target)
			if err != nil || done {
				return err
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func operationSettled(ctx context.Context, rt *app.Runtime, workspace, opID string) (bool, error) {
	if opID == "" {
		return true, nil
	}
	op, err := rt.API().GetOperation(ctx, workspace, opID)
	if err != nil {
		return false, err
	}
	if op.Status.Failed() {
		return false, api.ErrOperationFailed
	}
	return op.Status.Succeeded(), nil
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

func vmDisplayStatus(vm *api.VM) string {
	if s := strings.TrimSpace(vm.DisplayStatus); s != "" {
		return s
	}
	return strings.TrimSpace(vm.Status)
}

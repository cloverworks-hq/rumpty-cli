package firewall

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	applyPollInterval = 2 * time.Second
	applyPollTimeout  = 90 * time.Second
)

// waitForPolicyApply polls a firewall.apply operation until it succeeds or
// fails, so commands that change a policy report the real outcome.
func waitForPolicyApply(ctx context.Context, rt *app.Runtime, workspace, operationID, policy string, spin *term.Spinner) error {
	spin.Update("Applying the policy")
	var op api.Operation
	still := app.StillRunning{What: "Policy " + policy + " is still being applied", Check: "rumpty firewall get " + policy}
	err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		var err error
		op, err = api.WaitOperation(ctx, rt.API(), workspace, operationID, api.WaitOptions{Interval: applyPollInterval, Timeout: applyPollTimeout})
		return err
	})
	switch {
	case errors.Is(err, api.ErrOperationFailed):
		return fmt.Errorf("the operation failed (%s)", op.ResourceUID)
	case errors.Is(err, api.ErrOperationTimeout):
		return fmt.Errorf("the apply operation %s did not finish in 90s (status %s)", operationID, op.Status)
	}
	return err
}

func policyHint(p *api.FirewallPolicy) string {
	if p.Slug != "" {
		return p.Slug
	}
	return p.Name
}

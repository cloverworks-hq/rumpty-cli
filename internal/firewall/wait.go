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
func waitForPolicyApply(ctx context.Context, rt *app.Runtime, workspace, operationID string, spin *term.Spinner) error {
	spin.Update("Applying the policy")
	op, err := api.WaitOperation(ctx, rt.API(), workspace, operationID, api.WaitOptions{Interval: applyPollInterval, Timeout: applyPollTimeout})
	switch {
	case errors.Is(err, api.ErrOperationFailed):
		return fmt.Errorf("the operation failed (%s)", op.ResourceUID)
	case errors.Is(err, api.ErrOperationTimeout):
		return fmt.Errorf("the apply operation %s did not finish in 90s (status %s)", operationID, op.Status)
	}
	return err
}

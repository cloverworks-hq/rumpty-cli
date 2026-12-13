package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	deletePollInterval = 2 * time.Second
	deletePollTimeout  = 10 * time.Minute
)

// DeleteOptions are the flags of rumpty deploy rm.
type DeleteOptions struct {
	Yes    bool
	Detach bool
	JSON   bool
}

type deleteResult struct {
	Deployment string `json:"deployment"`
	Slug       string `json:"slug"`
	Workspace  string `json:"workspace"`
	Operation  string `json:"operation_id,omitempty"`
	Status     string `json:"status"`
	Unlinked   bool   `json:"unlinked"`
}

// Delete deletes a deployment after asking for confirmation, unless
// opts.Yes is set, and waits for the teardown unless opts.Detach is set.
// A link file in the current folder that points at the deployment is removed.
func Delete(ctx context.Context, rt *app.Runtime, ref string, opts DeleteOptions) error {
	dir, err := os.Getwd()
	if err != nil {
		rumptylog.Debug("finding the current folder failed", "error", err)
		dir = ""
	}
	return deleteDeployment(ctx, rt, dir, rt.Streams.InputIsTerminal(), ref, opts)
}

func deleteDeployment(ctx context.Context, rt *app.Runtime, dir string, interactive bool, ref string, opts DeleteOptions) error {
	w := rt.ErrOut()
	started := time.Now()
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartSpinner(w, "Finding "+strings.TrimSpace(ref))
	defer func() { spin.Stop() }()

	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	if !opts.Yes {
		spin.Stop()
		if !interactive {
			return fmt.Errorf("refusing to delete deployment %s without confirmation; pass --yes to skip the prompt", deployment.Slug)
		}
		ok, err := term.Confirm(rt.Streams.In, w, deleteQuestion(deployment.Slug, workspace))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Deleting "+deployment.Slug)
	} else {
		spin.Update("Deleting " + deployment.Slug)
	}

	op, err := rt.API().DeleteDeployment(ctx, workspace, deployment.UID, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("delete deployment %s: %w", deployment.Slug, err)
	}
	spin.Stop()
	result := &deleteResult{
		Deployment: deployment.UID,
		Slug:       deployment.Slug,
		Workspace:  workspace,
		Operation:  op.OperationID,
		Status:     op.Status,
		Unlinked:   unlinkDeleted(w, dir, deployment.UID),
	}

	opID := strings.TrimSpace(op.OperationID)
	status := api.OperationStatus(op.Status)
	deleted := term.Success(w, "Deleted "+deployment.Slug)
	switch {
	case status.Failed():
		err = fmt.Errorf("deleting %s failed; see rumpty ops get %s --ws %s", deployment.Slug, opID, workspace)
	case status.Succeeded():
		fmt.Fprintln(w, deleted+term.Muted(w, " ("+term.Elapsed(time.Since(started))+")"))
	case opID == "":
		fmt.Fprintln(w, term.Success(w, "Deletion of "+deployment.Slug+" started"))
	case opts.Detach:
		fmt.Fprintln(w, term.Success(w, "Deleting "+deployment.Slug+" in the background"))
		fmt.Fprintln(w, term.Muted(w, "Check with: rumpty ops get "+opID+" --ws "+workspace))
	default:
		spin = term.StartSpinner(w, "Waiting for "+deployment.Slug+" to be deleted")
		var final api.Operation
		final, err = waitForDeploymentDelete(ctx, rt, spin, workspace, opID, deployment.Slug)
		spin.Stop()
		if final.Status != "" {
			result.Status = string(final.Status)
		}
		if err == nil {
			fmt.Fprintln(w, deleted+term.Muted(w, " ("+term.Elapsed(time.Since(started))+")"))
		}
	}
	if opts.JSON {
		if werr := term.WriteJSON(rt.Streams.Out, result); werr != nil && err == nil {
			err = werr
		}
	}
	return err
}

func deleteQuestion(slug, workspace string) string {
	return fmt.Sprintf("Delete deployment %s in workspace %s? Its app, runs and uploaded sources are removed. This can't be undone.", slug, workspace)
}

func waitForDeploymentDelete(ctx context.Context, rt *app.Runtime, spin *term.Spinner, workspace, opID, slug string) (api.Operation, error) {
	var final api.Operation
	still := app.StillRunning{What: "Deployment " + slug + " is still being deleted", Check: "rumpty ops get " + opID}
	err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		var err error
		final, err = api.WaitOperation(ctx, rt.API(), workspace, opID, api.WaitOptions{Interval: deletePollInterval, Timeout: deletePollTimeout})
		return err
	})
	switch {
	case errors.Is(err, api.ErrOperationTimeout):
		return final, fmt.Errorf("timed out waiting for %s to be deleted; check with: rumpty ops get %s --ws %s", slug, opID, workspace)
	case errors.Is(err, api.ErrOperationFailed):
		return final, fmt.Errorf("deleting %s failed; see rumpty ops get %s --ws %s", slug, opID, workspace)
	}
	return final, err
}

func unlinkDeleted(w io.Writer, dir, deploymentUID string) bool {
	if dir == "" {
		return false
	}
	link, err := readLink(dir)
	if err != nil {
		rumptylog.Debug("reading the link file failed", "error", err)
		return false
	}
	if link == nil || strings.TrimSpace(link.Deployment) != deploymentUID {
		return false
	}
	if err := os.Remove(filepath.Join(dir, linkPath)); err != nil {
		fmt.Fprintln(w, term.Muted(w, "Could not remove "+linkPath+", which links this folder to the deployment: "+err.Error()))
		return false
	}
	fmt.Fprintln(w, term.Muted(w, "Removed "+linkPath+", which linked this folder to the deployment"))
	return true
}

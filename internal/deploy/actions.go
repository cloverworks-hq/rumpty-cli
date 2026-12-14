package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Redeploy rebuilds and deploys a deployment's branch. With follow it shows
// the new run's progress until it finishes, or its whole log with fullLog.
func Redeploy(ctx context.Context, rt *app.Runtime, ref string, follow, fullLog bool, format term.OutputFormat) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Starting a deploy of "+strings.TrimSpace(ref))
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		spin.Stop()
		return err
	}
	op, err := rt.API().Redeploy(ctx, strings.TrimSpace(rt.Config.Workspace), deployment.UID, api.NewIdempotencyKey())
	spin.Stop()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Deploying "+deployment.Slug+runSuffix(&op)))
	if !follow {
		fmt.Fprintln(w, term.Muted(w, "Watch it with: rumpty deploy logs "+deployment.Slug+" -f"))
		return nil
	}
	run := ""
	if op.Run != nil {
		run = op.Run.UID
	}
	return FollowRun(ctx, rt, deployment.UID, run, format, !fullLog)
}

// Restart restarts the running app without rebuilding it.
func Restart(ctx context.Context, rt *app.Runtime, ref string) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Restarting "+strings.TrimSpace(ref))
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		spin.Stop()
		return err
	}
	_, err = rt.API().RestartDeployment(ctx, strings.TrimSpace(rt.Config.Workspace), deployment.UID, api.NewIdempotencyKey())
	spin.Stop()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Restart of "+deployment.Slug+" queued"))
	fmt.Fprintln(w, term.Muted(w, "See the app's output with: rumpty deploy logs "+deployment.Slug+" --app"))
	return nil
}

// Rollback deploys an earlier run's image again without rebuilding. It asks
// for confirmation unless yes is set, and refuses without a terminal.
func Rollback(ctx context.Context, rt *app.Runtime, ref, runRef string, yes, follow, fullLog bool, format term.OutputFormat) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Finding "+strings.TrimSpace(ref))
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		spin.Stop()
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	runs, err := rt.API().ListDeploymentRuns(ctx, workspace, deployment.UID)
	spin.Stop()
	if err != nil {
		return err
	}
	if strings.TrimSpace(runRef) == "" {
		return fmt.Errorf("pick the run to go back to with --run; see `rumpty deploy runs %s`", deployment.Slug)
	}
	target, err := pickRun(runs, runRef, deployment.Slug)
	if err != nil {
		return err
	}
	if target.Status != "ready" {
		return fmt.Errorf("run %s is %s; only a run that deployed successfully can be rolled back to", shortID(target.UID), target.Status)
	}
	if !yes {
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to roll back %s without confirmation; pass --yes to skip the prompt", deployment.Slug)
		}
		ok, err := term.Confirm(rt.Streams.In, w, rollbackQuestion(deployment.Slug, &target))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
	}
	op, err := rt.API().RollbackDeployment(ctx, workspace, deployment.UID, target.UID, api.NewIdempotencyKey())
	if err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Rolling "+deployment.Slug+" back to run "+shortID(target.UID)+runSuffix(&op)))
	if !follow {
		fmt.Fprintln(w, term.Muted(w, "Watch it with: rumpty deploy logs "+deployment.Slug+" -f"))
		return nil
	}
	run := ""
	if op.Run != nil {
		run = op.Run.UID
	}
	followCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = FollowRun(followCtx, rt, deployment.UID, run, format, !fullLog)
	if followCtx.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func rollbackQuestion(slug string, run *api.DeploymentRun) string {
	q := "Roll " + slug + " back to run " + shortID(run.UID)
	if t := formatTime(run.CreatedAt, "2006-01-02 15:04"); t != "" {
		q += " from " + t
	}
	if msg := firstLine(run.CommitMessage); msg != "" {
		q += fmt.Sprintf(" (%q)", msg)
	}
	return q + "?"
}

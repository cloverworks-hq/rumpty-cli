package kubernetes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// CreateOpts carries the optional flags for creating a cluster.
type CreateOpts struct {
	Version              string
	Image                string
	ControlPlanePlanSlug string
	WorkerPlanSlug       string
	Workers              int
}

// Create queues a new Kubernetes cluster and waits until it is running.
func Create(ctx context.Context, rt *app.Runtime, name string, opts CreateOpts) error {
	w := rt.ErrOut()
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(w, "Creating cluster "+name)
	result, err := rt.API().CreateCluster(ctx, workspace, &api.CreateClusterRequest{
		Name:                 name,
		Version:              strings.TrimSpace(opts.Version),
		ImageSlug:            strings.TrimSpace(opts.Image),
		ControlPlanePlanSlug: strings.TrimSpace(opts.ControlPlanePlanSlug),
		WorkerPlanSlug:       strings.TrimSpace(opts.WorkerPlanSlug),
		WorkerCount:          opts.Workers,
	}, api.NewIdempotencyKey())
	if err != nil {
		spin.Stop()
		return err
	}
	if err := waitForCluster(ctx, rt, workspace, result.OperationID, name, "being created", spin); err != nil {
		return err
	}

	spin.Update("Waiting for " + name + " to be ready")
	var cluster api.Cluster
	err = rt.Wait(ctx, spin, clusterStill(name, "being created"), func(ctx context.Context) error {
		var err error
		cluster, err = waitForRunning(ctx, rt, workspace, result.Cluster.UID, name)
		return err
	})
	spin.Stop()
	if err != nil {
		return err
	}
	fmt.Fprintln(rt.Streams.Out, term.Success(rt.Streams.Out, fmt.Sprintf("Cluster %s is running (endpoint %s)", cluster.Name, cluster.Endpoint)))
	return nil
}

func waitForRunning(ctx context.Context, rt *app.Runtime, workspace, uid, name string) (api.Cluster, error) {
	deadline := time.Now().Add(pollTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return api.Cluster{}, err
		}
		if time.Now().After(deadline) {
			return api.Cluster{}, fmt.Errorf("timed out waiting for cluster %s to become ready", name)
		}
		cluster, err := rt.API().GetCluster(ctx, workspace, uid)
		if err != nil {
			return api.Cluster{}, err
		}
		switch strings.ToLower(strings.TrimSpace(cluster.Status)) {
		case "running":
			return cluster, nil
		case "failed":
			return api.Cluster{}, fmt.Errorf("cluster %s failed to provision", name)
		}
		select {
		case <-ctx.Done():
			return api.Cluster{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

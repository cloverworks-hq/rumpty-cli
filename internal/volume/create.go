package volume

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
	pollInterval = 2 * time.Second
	pollTimeout  = 5 * time.Minute
)

// Create queues a new volume and waits until it is available.
func Create(ctx context.Context, rt *app.Runtime, name string, sizeGiB int, zone, filesystem, description string) error {
	if sizeGiB < 1 || sizeGiB > 1024 {
		return fmt.Errorf("volume size must be between 1 and 1024 GiB, got %d", sizeGiB)
	}

	w := rt.ErrOut()
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartLoading(w, "Creating volume "+name)
	result, err := rt.API().CreateVolume(ctx, workspace, api.CreateVolumeRequest{
		Name:        name,
		Description: description,
		SizeGiB:     sizeGiB,
		ZoneSlug:    zone,
		Filesystem:  filesystem,
	})
	if err != nil {
		spin.Stop()
		return err
	}

	volume := result.Volume
	if err := waitForVolume(ctx, rt, workspace, result.OperationID, volume.Name, "being created", spin); err != nil {
		return err
	}
	spin.Stop()

	fmt.Fprintln(rt.Streams.Out, term.Success(rt.Streams.Out, fmt.Sprintf("Created volume %s (%d GiB, %s)", volume.Name, volume.SizeGiB, volume.ZoneSlug)))
	return nil
}

// Rm deletes a volume matched by uid, name or slug.
func Rm(ctx context.Context, rt *app.Runtime, ref string, yes bool) error {
	w := rt.ErrOut()
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(w, "Finding volume")
	volumes, err := rt.API().ListVolumes(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}
	target, err := findVolume(volumes, ref, workspace)
	if err != nil {
		return err
	}

	if !yes {
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to delete volume %s without confirmation; pass --yes to skip the prompt", target.Name)
		}
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Delete volume %s? Everything stored on it is destroyed. Detach it first", target.Name))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
	}

	spin = term.StartLoading(w, "Deleting "+target.Name)
	result, err := rt.API().DeleteVolume(ctx, workspace, target.UID)
	if err != nil {
		spin.Stop()
		return err
	}
	if err := waitForVolume(ctx, rt, workspace, result.OperationID, target.Name, "being deleted", spin); err != nil {
		return err
	}
	spin.Stop()

	fmt.Fprintln(rt.Streams.Out, term.Success(rt.Streams.Out, fmt.Sprintf("Deleted volume %s", target.Name)))
	return nil
}

// waitForVolume polls the volume operation until it succeeds or fails.
func waitForVolume(ctx context.Context, rt *app.Runtime, workspace, operationID, name, doing string, spin *term.Spinner) error {
	if strings.TrimSpace(operationID) == "" {
		return nil
	}
	spin.Update("Waiting for " + name)

	still := app.StillRunning{What: "Volume " + name + " is still " + doing, Check: "rumpty volume ls"}
	err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
		_, err := api.WaitOperation(ctx, rt.API(), workspace, operationID, api.WaitOptions{Interval: pollInterval, Timeout: pollTimeout})
		return err
	})
	switch {
	case errors.Is(err, api.ErrOperationTimeout):
		return fmt.Errorf("timed out waiting for volume %s", name)
	case errors.Is(err, api.ErrOperationFailed):
		return fmt.Errorf("operation failed for volume %s", name)
	}
	return err
}

func findVolume(volumes []api.Volume, ref, workspaceSlug string) (api.Volume, error) {
	var matches []api.Volume
	for i := range volumes {
		v := &volumes[i]
		if v.UID == ref || v.Name == ref || v.Slug == ref {
			matches = append(matches, *v)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return api.Volume{}, fmt.Errorf("no volume %q in workspace %s", ref, workspaceSlug)
	default:
		uids := make([]string, 0, len(matches))
		for i := range matches {
			uids = append(uids, matches[i].UID)
		}
		return api.Volume{}, fmt.Errorf("multiple volumes match %q: %s", ref, strings.Join(uids, ", "))
	}
}

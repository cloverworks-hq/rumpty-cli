package buckets

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var ErrNotConfirmed = errors.New("aborted")

func Delete(ctx context.Context, rt *app.Runtime, ref string, yes bool) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Finding "+ref)
	defer spin.Stop()

	buckets, err := rt.API().ListAssetBuckets(ctx, workspace)
	if err != nil {
		return err
	}
	target, err := findBucket(buckets, ref, workspace)
	if err != nil {
		return err
	}
	spin.Stop()

	if !yes {
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to delete bucket %s without confirmation; pass --yes to skip the prompt", target.Name)
		}
		confirm, err := term.Confirm(rt.Streams.In, rt.ErrOut(), fmt.Sprintf("Delete bucket %s?", target.Name))
		if err != nil {
			return err
		}
		if !confirm {
			return ErrNotConfirmed
		}
	}

	spin = term.StartLoading(rt.ErrOut(), "Deleting "+target.Name)
	defer spin.Stop()

	if err := rt.API().DeleteAssetBucket(ctx, workspace, target.UID); err != nil {
		return err
	}
	spin.Stop()

	w := rt.Streams.Out
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Deleted %s", target.Name)))
	return nil
}

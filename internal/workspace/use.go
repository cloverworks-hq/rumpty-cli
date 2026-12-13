package workspace

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func Use(ctx context.Context, rt *app.Runtime, slug string) error {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return config.NewUsageError("missing workspace slug")
	}
	spin := term.StartLoading(rt.ErrOut(), "Loading workspaces")
	workspaces, err := rt.API().ListWorkspaces(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	slugs := make([]string, 0, len(workspaces))
	for i := range workspaces {
		if workspaces[i].Slug == slug {
			if err := rt.Config.SaveDefaultWorkspace(slug); err != nil {
				return err
			}
			fmt.Fprintf(rt.Streams.Out, "Default workspace: %s\n", slug)
			return nil
		}
		slugs = append(slugs, workspaces[i].Slug)
	}
	if len(slugs) == 0 {
		return fmt.Errorf("workspace %q not found; you are not a member of any workspace", slug)
	}
	return fmt.Errorf("workspace %q not found; your workspaces: %s", slug, strings.Join(slugs, ", "))
}

func ClearDefault(rt *app.Runtime) error {
	if err := credentials.ClearWorkspace(); err != nil {
		return err
	}
	fmt.Fprintln(rt.Streams.Out, "Default workspace cleared.")
	return nil
}

func Current(rt *app.Runtime) error {
	from := map[string]string{
		config.WorkspaceFromFlag:  "--ws",
		config.WorkspaceFromEnv:   "$" + config.EnvWorkspace,
		config.WorkspaceFromSaved: "rumpty workspaces use",
	}[rt.Config.WorkspaceSource()]
	if from == "" {
		return config.NewUsageError("no workspace set; run rumpty workspaces use <slug>")
	}
	fmt.Fprintf(rt.Streams.Out, "%s (from %s)\n", rt.Config.Workspace, from)
	return nil
}

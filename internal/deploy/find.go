package deploy

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
)

// Find returns the deployment whose slug, name or uid is ref.
func Find(ctx context.Context, rt *app.Runtime, ref string) (api.Deployment, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return api.Deployment{}, fmt.Errorf("deployment name is required")
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	deployments, err := rt.API().ListDeployments(ctx, workspace)
	if err != nil {
		return api.Deployment{}, err
	}
	for i := range deployments {
		if deployments[i].Slug == ref || deployments[i].UID == ref {
			return deployments[i], nil
		}
	}
	var matches []api.Deployment
	for i := range deployments {
		if strings.EqualFold(deployments[i].Name, ref) {
			matches = append(matches, deployments[i])
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		slugs := make([]string, len(matches))
		for i := range matches {
			slugs[i] = matches[i].Slug
		}
		return api.Deployment{}, fmt.Errorf("%q matches %d deployments (%s); use the slug", ref, len(matches), strings.Join(slugs, ", "))
	}
	return api.Deployment{}, fmt.Errorf("deployment %q not found in workspace %s; see `rumpty deploy ls`", ref, workspace)
}

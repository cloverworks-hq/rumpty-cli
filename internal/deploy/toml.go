package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

type tomlApplied struct {
	Settings []string `json:"settings"`
	Env      []string `json:"env"`
	Ignored  []string `json:"ignored,omitempty"`
}

var tomlFields = []struct {
	field, label string
	set          func(*api.UpdateDeploymentRequest) bool
}{
	{"root_directory", "root", func(r *api.UpdateDeploymentRequest) bool { return r.RootDirectory != nil }},
	{"dockerfile_path", "dockerfile", func(r *api.UpdateDeploymentRequest) bool { return r.DockerfilePath != nil }},
	{"build_command", "build command", func(r *api.UpdateDeploymentRequest) bool { return r.BuildCommand != nil }},
	{"start_command", "start command", func(r *api.UpdateDeploymentRequest) bool { return r.StartCommand != nil }},
	{"port", "port", func(r *api.UpdateDeploymentRequest) bool { return r.Port != nil }},
	{"health_check_path", "health path", func(r *api.UpdateDeploymentRequest) bool { return r.HealthCheckPath != nil }},
	{"min_replicas", "scale", func(r *api.UpdateDeploymentRequest) bool { return r.MinReplicas != nil }},
	{"max_replicas", "scale", func(r *api.UpdateDeploymentRequest) bool { return r.MaxReplicas != nil }},
	{"target_request_rate", "scale", func(r *api.UpdateDeploymentRequest) bool { return r.TargetRequestRate != nil }},
	{"scale_to_zero_enabled", "scale", func(r *api.UpdateDeploymentRequest) bool { return r.ScaleToZeroEnabled != nil }},
	{"scale_to_zero_idle_minutes", "scale", func(r *api.UpdateDeploymentRequest) bool { return r.ScaleToZeroIdleMinutes != nil }},
}

func loadToml(path, consequence string) (*rumptytoml.Config, error) {
	cfg, err := rumptytoml.Load(path)
	if errors.Is(err, rumptytoml.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, invalidToml(filepath.Join(path, rumptytoml.FileName), err, consequence)
	}
	if !hasTomlSettings(cfg) {
		return nil, nil
	}
	return cfg, nil
}

func invalidToml(file string, err error, consequence string) error {
	var list rumptytoml.Errors
	if !errors.As(err, &list) {
		return fmt.Errorf("reading %s%s: %w", file, consequence, err)
	}
	lines := make([]string, len(list))
	for i, e := range list {
		if e.Line > 0 {
			lines[i] = fmt.Sprintf("%s:%d: %s", file, e.Line, e.Message)
		} else {
			lines[i] = file + ": " + e.Message
		}
	}
	return fmt.Errorf("%s is not valid%s: %w", file, consequence, errors.New(strings.Join(lines, "\n")))
}

func tomlRequest(cfg *rumptytoml.Config) *api.UpdateDeploymentRequest {
	req := &api.UpdateDeploymentRequest{
		RootDirectory:     cfg.Root,
		DockerfilePath:    cfg.Build.Dockerfile,
		BuildCommand:      cfg.Build.Command,
		StartCommand:      cfg.Run.Command,
		Port:              cfg.Run.Port,
		HealthCheckPath:   cfg.Health.Path,
		MinReplicas:       cfg.Scale.MinInstances,
		MaxReplicas:       cfg.Scale.MaxInstances,
		TargetRequestRate: cfg.Scale.RequestsPerSecondPerInstance,
	}
	if n := cfg.Scale.SleepWhenIdleMinutes; n != nil {
		enabled := *n > 0
		req.ScaleToZeroEnabled = &enabled
		if enabled {
			req.ScaleToZeroIdleMinutes = n
		}
	}
	return req
}

func requestFields(req *api.UpdateDeploymentRequest) []string {
	fields := []string{}
	for _, f := range tomlFields {
		if f.set(req) {
			fields = append(fields, f.field)
		}
	}
	return fields
}

func envKeys(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func tomlSummary(applied *tomlApplied) string {
	var parts []string
	for _, f := range tomlFields {
		if slices.Contains(applied.Settings, f.field) && !slices.Contains(parts, f.label) {
			parts = append(parts, f.label)
		}
	}
	if n := len(applied.Env); n > 0 {
		parts = append(parts, term.Plural(n, "env var", "env vars"))
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

func tomlPlan(cfg *rumptytoml.Config) *tomlApplied {
	plan := &tomlApplied{Settings: requestFields(tomlRequest(cfg)), Env: envKeys(cfg.Env)}
	if cfg.Build.Method != nil {
		plan.Ignored = []string{"build.method"}
	}
	return plan
}

func hasTomlSettings(cfg *rumptytoml.Config) bool {
	plan := tomlPlan(cfg)
	return len(plan.Settings) > 0 || len(plan.Env) > 0 || len(plan.Ignored) > 0
}

func printTomlPlan(w io.Writer, plan *tomlApplied) {
	msg := "Would apply rumpty.toml: " + tomlSummary(plan) + "."
	if len(plan.Ignored) > 0 {
		msg += " This server version ignores " + strings.Join(plan.Ignored, " and ") + "."
	}
	fmt.Fprintln(w, term.Muted(w, msg+" Nothing was changed."))
}

func checkTomlPort(cfg *rumptytoml.Config, flagPort int) error {
	if cfg == nil || cfg.Run.Port == nil || flagPort == 0 || flagPort == *cfg.Run.Port {
		return nil
	}
	return config.NewUsageError("--port %d differs from port = %d in rumpty.toml; change one of them", flagPort, *cfg.Run.Port)
}

func applyToml(ctx context.Context, rt *app.Runtime, workspace string, deployment *api.Deployment, cfg *rumptytoml.Config) (*tomlApplied, error) {
	w := rt.ErrOut()
	req := tomlRequest(cfg)
	applied := &tomlApplied{Env: []string{}}
	applied.Ignored = tomlPlan(cfg).Ignored
	if req.DockerfilePath != nil {
		fresh, err := rt.API().GetDeployment(ctx, workspace, deployment.UID)
		if err != nil {
			return nil, err
		}
		if fresh.DockerfilePath == nil {
			applied.Ignored = append(applied.Ignored, "build.dockerfile")
			req.DockerfilePath = nil
		}
	}
	if len(applied.Ignored) > 0 {
		fmt.Fprintln(w, term.Bold(w, "Warning: this server version ignores "+strings.Join(applied.Ignored, " and ")+" in rumpty.toml; the build method is detected as before"))
	}
	applied.Settings = requestFields(req)
	if len(applied.Settings) > 0 {
		spin := term.StartSpinner(w, "Applying rumpty.toml to "+deployment.Slug)
		_, err := rt.API().UpdateDeployment(ctx, workspace, deployment.UID, req)
		spin.Stop()
		if err != nil {
			return nil, tomlRefused(err, strings.Join(applied.Settings, ", "), nil)
		}
	}
	set, failed, err := applyTomlEnv(ctx, rt, workspace, deployment, cfg.Env)
	if err != nil {
		return nil, tomlRefused(err, "env."+failed, append(slices.Clone(applied.Settings), set...))
	}
	applied.Env = append(applied.Env, set...)
	fmt.Fprintln(w, term.Success(w, "Applied rumpty.toml: "+tomlSummary(applied)))
	return applied, nil
}

func applyTomlEnv(ctx context.Context, rt *app.Runtime, workspace string, deployment *api.Deployment, env map[string]string) (set []string, failed string, err error) {
	if len(env) == 0 {
		return nil, "", nil
	}
	w := rt.ErrOut()
	vars, err := rt.API().ListDeploymentEnvVars(ctx, workspace, deployment.UID)
	if err != nil {
		return nil, "", err
	}
	current := make(map[string]api.DeploymentEnvVar, len(vars))
	for i := range vars {
		current[vars[i].Key] = vars[i]
	}
	for _, key := range envKeys(env) {
		existing, ok := current[key]
		if ok && existing.IsSecret {
			fmt.Fprintln(w, term.Bold(w, "Warning: "+key+" is a secret on "+deployment.Slug+"; rumpty.toml leaves it as it is"))
			continue
		}
		if ok {
			same, err := envValueIs(ctx, rt, workspace, deployment.UID, existing.UID, env[key])
			if err != nil {
				return set, key, err
			}
			if same {
				continue
			}
		}
		plain := false
		req := api.SetDeploymentEnvVarRequest{Key: key, Value: env[key], IsSecret: &plain}
		if _, err := rt.API().SetDeploymentEnvVar(ctx, workspace, deployment.UID, req); err != nil {
			return set, key, err
		}
		set = append(set, key)
	}
	return set, "", nil
}

func tomlRefused(err error, sent string, saved []string) error {
	state := "Nothing was deployed"
	if len(saved) > 0 {
		state = "Already saved: " + strings.Join(saved, ", ") + ". Nothing was deployed"
	}
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || (apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity) {
		return fmt.Errorf("applying rumpty.toml (%s) failed. %s: %w", sent, state, err)
	}
	refused := *apiErr
	refused.Message = "rumpty.toml: " + apiErr.Error()
	refused.Action = strings.TrimSpace("Sent: " + sent + ". " + state + "; fix rumpty.toml and deploy again.\n" + apiErr.Action)
	return &refused
}

func envValueIs(ctx context.Context, rt *app.Runtime, workspace, deploymentUID, envUID, value string) (bool, error) {
	revealed, err := rt.API().RevealDeploymentEnvVar(ctx, workspace, deploymentUID, envUID)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		return false, nil
	}
	return err == nil && revealed.Value == value, err
}

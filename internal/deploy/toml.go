package deploy

import (
	"context"
	"encoding/json"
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

var tomlLabels = []struct{ field, label string }{
	{"root_directory", "root"},
	{api.BuildMethodField, "build method"},
	{"dockerfile_path", "dockerfile"},
	{"build_command", "build command"},
	{"start_command", "start command"},
	{"port", "port"},
	{"health_check_path", "health path"},
	{"min_replicas", "scale"},
	{"max_replicas", "scale"},
	{"target_request_rate", "scale"},
	{"scale_to_zero_enabled", "scale"},
	{"scale_to_zero_idle_minutes", "scale"},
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
		BuildMethod:       cfg.Build.Method,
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
	data, err := json.Marshal(req)
	if err != nil {
		return nil
	}
	var set map[string]json.RawMessage
	if err := json.Unmarshal(data, &set); err != nil {
		return nil
	}
	fields := []string{}
	for _, l := range tomlLabels {
		if _, ok := set[l.field]; ok {
			fields = append(fields, l.field)
		}
	}
	return fields
}

func buildKeys(cfg *rumptytoml.Config) []string {
	var keys []string
	if cfg.Build.Method != nil {
		keys = append(keys, "build.method")
	}
	if cfg.Build.Dockerfile != nil {
		keys = append(keys, "build.dockerfile")
	}
	return keys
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
	for _, l := range tomlLabels {
		if slices.Contains(applied.Settings, l.field) && !slices.Contains(parts, l.label) {
			parts = append(parts, l.label)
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
	return &tomlApplied{Settings: requestFields(tomlRequest(cfg)), Env: envKeys(cfg.Env)}
}

func hasTomlSettings(cfg *rumptytoml.Config) bool {
	plan := tomlPlan(cfg)
	return len(plan.Settings) > 0 || len(plan.Env) > 0
}

func printTomlPlan(w io.Writer, plan *tomlApplied) {
	fmt.Fprintln(w, term.Muted(w, "Would apply rumpty.toml: "+tomlSummary(plan)+". Nothing was changed."))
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
	if req.BuildMethod != nil && api.BuildMethodField == "" {
		applied.Ignored = append(applied.Ignored, "build.method")
		req.BuildMethod = nil
	}
	if req.BuildMethod != nil || req.DockerfilePath != nil {
		fresh, err := rt.API().GetDeployment(ctx, workspace, deployment.UID)
		if err != nil {
			return nil, err
		}
		if fresh.DockerfilePath == nil {
			applied.Ignored = buildKeys(cfg)
			req.BuildMethod, req.DockerfilePath = nil, nil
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
			revealed, err := rt.API().RevealDeploymentEnvVar(ctx, workspace, deployment.UID, existing.UID)
			var apiErr *api.Error
			switch {
			case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden:
			case err != nil:
				return set, key, err
			case revealed.Value == env[key]:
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

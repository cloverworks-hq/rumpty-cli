package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

const (
	runStatusReady = "ready"
	sourceFormat   = "tar.gz"
	githubPrefix   = "https://github.com/"
	noAccessNote   = "You don't have access to this deployment's source (it needs permission to read secrets), so files can't be compared."
	notLinkedNote  = "This folder is not linked to a deployment, so there is nothing to compare it with. Pass --deployment <name>, or deploy it with rumpty deploy."
)

var errNoSourceAccess = errors.New("no access to the live source")

type DiffOptions struct {
	Deployment     string
	Stat           bool
	NameOnly       bool
	JSON           bool
	ExitCode       bool
	NoPager        bool
	IncludeSecrets bool
}

type diffResult struct {
	Deployment string          `json:"deployment,omitempty"`
	LiveRun    string          `json:"live_run,omitempty"`
	LiveCommit string          `json:"live_commit,omitempty"`
	CompareURL string          `json:"compare_url,omitempty"`
	Files      []source.Change `json:"files"`
	Settings   []settingChange `json:"settings"`
	Note       string          `json:"note,omitempty"`

	path    string
	since   string
	git     bool
	denied  bool
	branch  string
	tomlEnv int
}

type settingChange struct {
	Field string          `json:"field"`
	Label string          `json:"label"`
	Old   json.RawMessage `json:"old"`
	New   json.RawMessage `json:"new"`
}

func (r *diffResult) differs() bool {
	return len(r.Files) > 0 || len(r.Settings) > 0
}

func Diff(ctx context.Context, rt *app.Runtime, path string, opts *DiffOptions) error {
	dir, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cfg, err := loadToml(path, "")
	if err != nil {
		return err
	}
	result := &diffResult{Files: []source.Change{}, Settings: []settingChange{}, path: path}
	if path == "." {
		result.path = "./"
	}
	link, err := readLink(dir)
	if err != nil {
		return err
	}
	if link == nil && strings.TrimSpace(opts.Deployment) == "" {
		result.Note = notLinkedNote
		return writeDiff(rt, opts, result)
	}
	if err := rt.Config.ValidateForAuth(); err != nil {
		return config.NewUsageError("%v", err)
	}
	if err := compareLive(ctx, rt, path, dir, cfg, opts, result); err != nil {
		return err
	}
	if err := writeDiff(rt, opts, result); err != nil {
		return err
	}
	if opts.ExitCode && result.denied {
		return &cmdutil.ExitError{Code: 2}
	}
	if opts.ExitCode && result.differs() {
		return &cmdutil.ExitError{Code: 1}
	}
	return nil
}

func compareLive(ctx context.Context, rt *app.Runtime, path, dir string, cfg *rumptytoml.Config, opts *DiffOptions, result *diffResult) error {
	ws, deployment, err := pullTarget(ctx, rt, dir, opts.Deployment)
	if errors.Is(err, errNotLinked) {
		result.Note = notLinkedNote
		return nil
	}
	if err != nil {
		return err
	}
	result.Deployment = deployment.Slug
	run, err := liveRun(ctx, rt, ws.Slug, deployment.UID)
	if err != nil {
		return err
	}
	if run == nil {
		result.Note = deployment.Slug + " has no live run yet, so rumpty deploy would upload every file."
		return nil
	}
	result.LiveRun = run.UID
	result.since = formatTime(run.CreatedAt, "2006-01-02 15:04")
	if strings.TrimSpace(deployment.RepoURL) != "" || run.SourceUID == "" {
		result.git, result.LiveCommit, result.branch = true, run.CommitSHA, deployment.Branch
		result.CompareURL = compareURL(deployment.RepoURL, run.CommitSHA, deployment.Branch)
		return nil
	}
	listing, err := scanFolder(rt.ErrOut(), path, dir)
	if err != nil {
		return err
	}
	if !opts.IncludeSecrets {
		if err := listing.CheckSecrets(); err != nil {
			return err
		}
	}
	result.Files, err = diffSource(ctx, rt, ws.Slug, run.SourceUID, listing, !opts.Stat && !opts.NameOnly && !opts.JSON)
	if errors.Is(err, errNoSourceAccess) {
		result.Files, result.denied, result.Note = []source.Change{}, true, noAccessNote
	} else if err != nil {
		return err
	}
	if cfg != nil {
		result.Settings = settingChanges(&deployment, cfg)
		result.tomlEnv = len(cfg.Env)
	}
	return nil
}

func liveRun(ctx context.Context, rt *app.Runtime, workspace, deploymentUID string) (*api.DeploymentRun, error) {
	runs, err := rt.API().ListDeploymentRuns(ctx, workspace, deploymentUID)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		if runs[i].Status == runStatusReady {
			return &runs[i], nil
		}
	}
	return nil, nil
}

func diffSource(ctx context.Context, rt *app.Runtime, workspace, sourceUID string, listing *source.Listing, unified bool) ([]source.Change, error) {
	spin := term.StartLoading(rt.ErrOut(), "Comparing with the live source")
	defer spin.Stop()
	download, err := rt.API().GetDeploymentSourceDownload(ctx, workspace, sourceUID)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		return nil, errNoSourceAccess
	}
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil, errors.New("the live source can't be downloaded: the server does not offer it, or it was cleaned up")
	}
	if err != nil {
		return nil, err
	}
	if download.SizeBytes <= 0 || download.SHA256 == "" {
		return nil, errors.New("the server did not say the size and checksum of the live source; update the server or try again later")
	}
	if download.Format != sourceFormat {
		return nil, fmt.Errorf("the live source is a %q archive, which this version of rumpty can't read; update rumpty", download.Format)
	}
	body, err := rt.API().DownloadDeploymentSource(ctx, &download)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	sum := sha256.New()
	in := io.TeeReader(io.LimitReader(body, download.SizeBytes+1), sum)
	changes, err := listing.Diff(ctx, in, unified)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, in); err != nil {
		return nil, fmt.Errorf("downloading the live source: %w", err)
	}
	if !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), download.SHA256) {
		return nil, errors.New("the downloaded live source does not match its checksum; try again")
	}
	return changes, nil
}

func settingChanges(d *api.Deployment, cfg *rumptytoml.Config) []settingChange {
	want := tomlRequest(cfg)
	if d.DockerfilePath == nil {
		want.BuildMethod, want.DockerfilePath = nil, nil
	}
	if want.RootDirectory != nil {
		root := cleanRoot(*want.RootDirectory)
		want.RootDirectory = &root
	}
	root := cleanRoot(d.RootDirectory)
	method := tomlBuildMethod(d.BuildMethod)
	var dockerfile *string
	if d.DockerfilePath != nil {
		clean := cleanDockerfile(*d.DockerfilePath)
		dockerfile = &clean
	}
	have := &api.UpdateDeploymentRequest{
		RootDirectory:          &root,
		BuildMethod:            &method,
		DockerfilePath:         dockerfile,
		BuildCommand:           &d.BuildCommand,
		StartCommand:           &d.StartCommand,
		Port:                   &d.Port,
		HealthCheckPath:        &d.HealthCheckPath,
		MinReplicas:            &d.MinReplicas,
		MaxReplicas:            &d.MaxReplicas,
		TargetRequestRate:      &d.TargetRequestRate,
		ScaleToZeroEnabled:     &d.ScaleToZeroEnabled,
		ScaleToZeroIdleMinutes: &d.ScaleToZeroIdleMinutes,
	}
	oldValues, newValues := requestValues(have), requestValues(want)
	changes := []settingChange{}
	for _, field := range requestFields(want) {
		if string(oldValues[field]) != string(newValues[field]) {
			changes = append(changes, settingChange{Field: field, Label: settingLabel(field), Old: oldValues[field], New: newValues[field]})
		}
	}
	return changes
}

func settingLabel(field string) string {
	label, shared := field, 0
	for _, l := range tomlLabels {
		if l.field == field {
			label = l.label
		}
	}
	for _, l := range tomlLabels {
		if l.label == label {
			shared++
		}
	}
	if shared > 1 {
		return label + " (" + field + ")"
	}
	return label
}

func requestValues(req *api.UpdateDeploymentRequest) map[string]json.RawMessage {
	values := map[string]json.RawMessage{}
	if data, err := json.Marshal(req); err == nil {
		_ = json.Unmarshal(data, &values)
	}
	return values
}

func compareURL(repoURL, commit, branch string) string {
	repo := strings.TrimSuffix(strings.TrimSpace(repoURL), ".git")
	for _, prefix := range []string{githubPrefix, "git@github.com:", "ssh://git@github.com/"} {
		rest, ok := strings.CutPrefix(repo, prefix)
		if ok && strings.Count(rest, "/") == 1 && commit != "" && branch != "" {
			return githubPrefix + rest + "/compare/" + commit + "..." + branch
		}
	}
	return ""
}

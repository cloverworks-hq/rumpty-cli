package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

const (
	createKeyPrefix   = "rumpty-cli-deploy-"
	defaultAppName    = "app"
	sourceStatusReady = "ready"
)

var (
	ErrNotAFolder          = errors.New("not a folder")
	errStoppedBeforeDeploy = errors.New("stopped before the deploy started; nothing was deployed")
	errLinkGone            = errors.New("the linked deployment is gone")
)

type FolderOptions struct {
	Name           string
	Plan           string
	Port           int
	Deployment     string
	Message        string
	Yes            bool
	DryRun         bool
	JSON           bool
	Detach         bool
	IncludeSecrets bool
	Logs           bool

	toml *rumptytoml.Config
}

func (o *FolderOptions) validate() error {
	if o.Port != 0 && !source.ValidPort(o.Port) {
		return config.NewUsageError("--port must be between 1 and %d", source.MaxPort)
	}
	return nil
}

func (o *FolderOptions) checkSecrets(listing *source.Listing) error {
	if o.IncludeSecrets {
		return nil
	}
	return listing.CheckSecrets()
}

func (o *FolderOptions) hasSetupFlags() bool {
	return o.Name != "" || o.Plan != "" || o.Port != 0
}

type folderResult struct {
	Deployment string       `json:"deployment"`
	Slug       string       `json:"slug"`
	Workspace  string       `json:"workspace"`
	Run        string       `json:"run"`
	Status     string       `json:"status,omitempty"`
	URL        string       `json:"url"`
	Source     sourceResult `json:"source"`
	RumptyToml *tomlApplied `json:"rumpty_toml,omitempty"`

	run api.DeploymentRun
}

type sourceResult struct {
	UID       string `json:"uid"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Reused    bool   `json:"reused"`
}

type folderTarget struct {
	workspace  api.Workspace
	deployment *api.Deployment
	setup      *setupAnswers
	writeLink  bool
}

func CheckFolder(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return fmt.Errorf("%q is %w", path, ErrNotAFolder)
	}
	return err
}

func CheckWorkingFolder() error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("finding the current folder: %w", err)
	}
	if isHomeOrRoot(wd) {
		return config.NewUsageError("refusing to deploy your whole home or root folder; run rumpty deploy from your project's folder, or pass its path")
	}
	return nil
}

func isHomeOrRoot(dir string) bool {
	if filepath.Dir(dir) == dir {
		return true
	}
	home, err := os.UserHomeDir()
	return err == nil && filepath.Clean(home) == filepath.Clean(dir)
}

func Folder(ctx context.Context, rt *app.Runtime, path string, opts *FolderOptions) error {
	if err := opts.validate(); err != nil {
		return err
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cfg, err := loadToml(path, "; nothing was uploaded or changed")
	if err != nil {
		return err
	}
	if err := checkTomlPort(cfg, opts.Port); err != nil {
		return err
	}
	opts.toml = cfg
	listing, err := scanFolder(rt.ErrOut(), path, dir)
	if err != nil {
		return err
	}
	if opts.DryRun {
		return printDryRun(rt, listing, opts)
	}
	if err := opts.checkSecrets(listing); err != nil {
		return err
	}
	if len(listing.Files) == 0 {
		return fmt.Errorf("%s has no files to deploy", path)
	}
	if err := rt.Config.ValidateForAuth(); err != nil {
		return config.NewUsageError("%v", err)
	}

	target, err := resolveTarget(ctx, rt, dir, opts)
	if err != nil {
		return err
	}
	rt.Config.Workspace = target.workspace.Slug
	started := time.Now()
	w := rt.ErrOut()
	fmt.Fprintf(w, "%s%s\n\n", term.Bold(w, "Deploying "+target.name()), term.Muted(w, " to "+target.workspace.Slug))
	steps := term.NewTasks(w, stepLabelWidth)
	defer steps.Close()
	result, err := startFolderDeploy(ctx, rt, steps, dir, listing, target, opts)
	if err != nil {
		return err
	}
	if opts.Detach {
		steps.Finish(term.TaskDone, runDetail(result.Run), 0)
		steps.Close()
		fmt.Fprintln(w)
		fmt.Fprintln(w, term.Muted(w, "Watch it with: rumpty deploy logs "+result.Slug+" -f"))
		return printFolderResult(rt, opts, result, nil)
	}
	followErr := followBuild(ctx, rt, steps, opts, result, started)
	var stopped *app.InterruptedError
	if errors.As(followErr, &stopped) {
		return followErr
	}
	refreshResult(ctx, rt, result, followErr == nil)
	return printFolderResult(rt, opts, result, followErr)
}

func (t *folderTarget) name() string {
	if t.deployment != nil {
		return t.deployment.Slug
	}
	return t.setup.name
}

func scanFolder(w io.Writer, path, dir string) (*source.Listing, error) {
	spin := term.StartLoading(w, "Reading "+path)
	listing, err := source.Scan(dir)
	spin.Stop()
	if err != nil {
		return nil, err
	}
	for _, skipped := range listing.Skipped {
		fmt.Fprintln(w, term.Muted(w, "Skipped "+skipped))
	}
	return listing, nil
}

func newFolderResult(workspace string, deployment *api.Deployment, op *api.DeploymentOperation, src sourceResult) *folderResult {
	result := &folderResult{
		Deployment: deployment.UID,
		Slug:       deployment.Slug,
		Workspace:  workspace,
		URL:        deploymentURL(deployment),
		Source:     src,
	}
	if op.Run != nil {
		result.Run, result.Status, result.run = op.Run.UID, op.Run.Status, *op.Run
	}
	return result
}

func followBuild(ctx context.Context, rt *app.Runtime, steps *term.Tasks, opts *FolderOptions, result *folderResult, started time.Time) error {
	still := app.StillRunning{What: "The deploy of " + result.Slug + " is still running", Check: "rumpty deploy logs " + result.Slug + " -f"}
	if opts.Logs || opts.JSON || result.Run == "" {
		steps.Finish(term.TaskDone, runDetail(result.Run), 0)
		steps.Close()
		followRT := rt
		if opts.JSON {
			copied := *rt
			copied.Streams.Out = rt.ErrOut()
			followRT = &copied
		}
		return rt.Wait(ctx, nil, still, func(ctx context.Context) error {
			if err := FollowRun(ctx, followRT, result.Deployment, result.Run, term.OutputTable, !opts.Logs && !opts.JSON); err != nil {
				return err
			}
			return ctx.Err()
		})
	}
	progress := newBuildProgress(steps, result.Slug, result.Workspace)
	progress.since = started
	progress.retry = "run the same command with --logs"
	deployment := api.Deployment{UID: result.Deployment, Slug: result.Slug}
	run := result.run
	return rt.Wait(ctx, nil, still, func(ctx context.Context) error {
		if err := followRun(ctx, rt, &deployment, &run, term.OutputTable, progress); err != nil {
			return err
		}
		return ctx.Err()
	})
}

func runDetail(uid string) string {
	if uid == "" {
		return ""
	}
	return "run " + shortID(uid)
}

func refreshResult(ctx context.Context, rt *app.Runtime, result *folderResult, built bool) {
	if result.Run != "" {
		run, err := rt.API().GetDeploymentRun(ctx, result.Workspace, result.Deployment, result.Run)
		if err != nil {
			rumptylog.Debug("refreshing the run status failed", "error", err)
		} else {
			result.Status = run.Status
		}
	}
	if !built {
		return
	}
	fresh, err := rt.API().GetDeployment(ctx, result.Workspace, result.Deployment)
	if err != nil {
		rumptylog.Debug("refreshing the deployment URL failed", "error", err)
	} else if url := deploymentURL(&fresh); url != "" {
		result.URL = url
	}
	if result.URL != "" {
		w := rt.ErrOut()
		fmt.Fprintf(w, "\n  %s %s\n", term.Bold(w, "Live at"), term.Hyperlink(w, result.URL))
	}
}

func printFolderResult(rt *app.Runtime, opts *FolderOptions, result *folderResult, err error) error {
	if !opts.JSON {
		return err
	}
	if werr := term.WriteJSON(rt.Streams.Out, result); werr != nil && err == nil {
		return werr
	}
	return err
}

func deploymentURL(d *api.Deployment) string {
	if d.PublicURL != "" {
		return d.PublicURL
	}
	return d.DefaultPublicURL
}

type dryRunResult struct {
	*source.Listing
	RumptyToml *tomlApplied `json:"rumpty_toml,omitempty"`
}

func printDryRun(rt *app.Runtime, listing *source.Listing, opts *FolderOptions) error {
	secrets := opts.checkSecrets(listing)
	var plan *tomlApplied
	if opts.toml != nil {
		plan = tomlPlan(opts.toml)
	}
	if opts.JSON {
		if err := term.WriteJSON(rt.Streams.Out, dryRunResult{Listing: listing, RumptyToml: plan}); err != nil {
			return err
		}
		return secrets
	}
	table := term.NewTable(rt.Streams.Out, "SIZE", "PATH")
	for i := range listing.Files {
		f := &listing.Files[i]
		if f.Link != "" {
			table.Row("link", f.Path+" -> "+f.Link)
		} else {
			table.Row(term.Bytes(f.Size), f.Path)
		}
	}
	if err := table.Render(); err != nil {
		return err
	}
	rules := "no ignore file"
	if listing.IgnoreFile != "" {
		rules = "ignore rules from " + listing.IgnoreFile
	}
	w := rt.ErrOut()
	fmt.Fprintln(w, term.Muted(w, fmt.Sprintf("%s, %s (%s). Nothing was uploaded.", term.Plural(len(listing.Files), "file", "files"), term.Bytes(listing.TotalBytes), rules)))
	if plan != nil {
		printTomlPlan(w, plan)
	}
	return secrets
}

func resolveTarget(ctx context.Context, rt *app.Runtime, dir string, opts *FolderOptions) (*folderTarget, error) {
	spin := term.StartLoading(rt.ErrOut(), "Loading workspaces")
	workspaces, err := rt.API().ListWorkspaces(ctx)
	spin.Stop()
	if err != nil {
		return nil, err
	}
	link, err := readLink(dir)
	if err != nil {
		return nil, err
	}
	var flagWS *api.Workspace
	if rt.Config.WorkspaceSource() == config.WorkspaceFromFlag {
		ws, err := findWorkspace(workspaces, rt.Config.Workspace)
		if err != nil {
			return nil, err
		}
		flagWS = &ws
	}

	var target *folderTarget
	switch {
	case strings.TrimSpace(opts.Deployment) != "":
		target, err = namedTarget(ctx, rt, opts.Deployment, workspaces, flagWS, link)
	case link != nil && (flagWS == nil || flagWS.UID == link.Workspace):
		target, err = linkedTarget(ctx, rt, dir, opts, workspaces, link)
	default:
		if link != nil {
			w := rt.ErrOut()
			fmt.Fprintln(w, term.Muted(w, "This folder is linked to a deployment in another workspace; "+linkPath+" stays as it is."))
		}
		target, err = setupTarget(ctx, rt, dir, opts, workspaces, flagWS)
		if err == nil {
			target.writeLink = link == nil
		}
	}
	if err != nil {
		return nil, err
	}
	if d := target.deployment; d != nil && strings.TrimSpace(d.RepoURL) != "" {
		return nil, fmt.Errorf("%s builds from a git repository; deploy a folder to an app created with rumpty deploy, or use rumpty deploy redeploy %s", d.Slug, d.Slug)
	}
	return target, nil
}

func namedTarget(ctx context.Context, rt *app.Runtime, ref string, workspaces []api.Workspace, flagWS *api.Workspace, link *projectLink) (*folderTarget, error) {
	ws, err := deploymentWorkspace(workspaces, rt.Config.Workspace, flagWS, link)
	if err != nil {
		return nil, err
	}
	rt.Config.Workspace = ws.Slug
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return nil, err
	}
	return &folderTarget{workspace: ws, deployment: &deployment, writeLink: link == nil}, nil
}

func deploymentWorkspace(workspaces []api.Workspace, current string, flagWS *api.Workspace, link *projectLink) (api.Workspace, error) {
	if flagWS != nil {
		return *flagWS, nil
	}
	if link != nil {
		if ws, err := findWorkspace(workspaces, link.Workspace); err == nil {
			return ws, nil
		}
	}
	ambiguous := strings.TrimSpace(current) == "" && len(workspaces) > 1
	ws := defaultWorkspace(workspaces, current)
	if ws.UID == "" || ambiguous {
		return api.Workspace{}, config.NewUsageError("pass --ws with --deployment to say which workspace it is in")
	}
	return ws, nil
}

func linkedTarget(ctx context.Context, rt *app.Runtime, dir string, opts *FolderOptions, workspaces []api.Workspace, link *projectLink) (*folderTarget, error) {
	ws, deployment, err := linkedDeployment(ctx, rt, workspaces, link)
	if err == nil {
		if opts.hasSetupFlags() {
			w := rt.ErrOut()
			fmt.Fprintln(w, term.Muted(w, "--name, --plan and --port only apply when a deploy creates the app; this folder is linked to "+deployment.Slug))
		}
		return &folderTarget{workspace: ws, deployment: &deployment}, nil
	}
	if !errors.Is(err, errLinkGone) {
		return nil, err
	}
	if err := offerRelink(rt); err != nil {
		return nil, err
	}
	target, err := setupTarget(ctx, rt, dir, opts, workspaces, nil)
	if err != nil {
		return nil, err
	}
	target.writeLink = true
	return target, nil
}

func linkedDeployment(ctx context.Context, rt *app.Runtime, workspaces []api.Workspace, link *projectLink) (api.Workspace, api.Deployment, error) {
	ws, err := findWorkspace(workspaces, link.Workspace)
	if err != nil {
		return api.Workspace{}, api.Deployment{}, errLinkGone
	}
	deployment, err := rt.API().GetDeployment(ctx, ws.Slug, link.Deployment)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return api.Workspace{}, api.Deployment{}, errLinkGone
	}
	return ws, deployment, err
}

func offerRelink(rt *app.Runtime) error {
	w := rt.ErrOut()
	gone := "linked (" + linkPath + ") to a deployment that no longer exists or that you can no longer access"
	if !rt.Streams.InputIsTerminal() {
		return fmt.Errorf("this folder is %s; delete %s to set up a new deployment, or pass --deployment <name> to deploy to another one", gone, linkPath)
	}
	fmt.Fprintln(w, term.Error(w, "This folder is "+gone))
	ok, err := term.Confirm(rt.Streams.In, w, "Set up a new deployment for this folder?")
	if err != nil {
		return err
	}
	if !ok {
		return errSetupCancelled
	}
	return nil
}

func setupTarget(ctx context.Context, rt *app.Runtime, dir string, opts *FolderOptions, workspaces []api.Workspace, flagWS *api.Workspace) (*folderTarget, error) {
	spin := term.StartLoading(rt.ErrOut(), "Loading plans")
	plans, err := rt.API().ListDeploymentPlans(ctx)
	spin.Stop()
	if err != nil {
		return nil, err
	}
	flags := &setupFlags{name: opts.Name, plan: opts.Plan, port: opts.Port, yes: opts.Yes}
	if flags.port == 0 && opts.toml != nil && opts.toml.Run.Port != nil {
		flags.port = *opts.toml.Run.Port
	}
	if flagWS != nil {
		flags.workspace = flagWS.Slug
	}
	defaults := &setupDefaults{name: slugify(filepath.Base(dir)), workspace: rt.Config.Workspace, port: source.DetectPort(dir)}
	if defaults.name == "" {
		defaults.name = defaultAppName
	}
	answers, err := askSetup(newPrompter(rt.Streams.In, rt.ErrOut()), rt.Streams.InputIsTerminal(), flags, defaults, workspaces, plans)
	if err != nil {
		return nil, err
	}
	return &folderTarget{workspace: answers.workspace, setup: &answers}, nil
}

func startFolderDeploy(ctx context.Context, rt *app.Runtime, steps *term.Tasks, dir string, listing *source.Listing, target *folderTarget, opts *FolderOptions) (*folderResult, error) {
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	uiRT := *rt
	uiRT.Streams.ErrOut = steps
	src, err := packAndUpload(sigCtx, &uiRT, steps, dir, listing, target)
	if sigCtx.Err() != nil && (err == nil || errors.Is(err, context.Canceled)) {
		return nil, errStoppedBeforeDeploy
	}
	if err != nil {
		return nil, err
	}
	var applied *tomlApplied
	if opts.toml != nil {
		if target.deployment == nil {
			steps.Start(labelCreate, "")
			err := createWithoutDeploy(ctx, &uiRT, dir, target, src.UID)
			endStep(steps, err, target.setup.plan.Slug)
			if err != nil {
				return nil, err
			}
		}
		if sigCtx.Err() != nil {
			return nil, errStoppedBeforeDeploy
		}
		steps.Start(labelToml, "")
		applied, err = applyToml(ctx, &uiRT, target.workspace.Slug, target.deployment, opts.toml)
		if err != nil {
			endStep(steps, err, "")
			return nil, err
		}
		endStep(steps, nil, tomlSummary(applied))
		if sigCtx.Err() != nil {
			return nil, errStoppedBeforeDeploy
		}
	}
	if target.deployment == nil {
		steps.Start(labelCreate, "")
	} else {
		steps.Start(labelStart, "")
	}
	deployment, op, err := startDeploy(ctx, &uiRT, target, src.UID, opts.Message)
	if err != nil {
		endStep(steps, err, "")
		return nil, err
	}
	if target.deployment == nil {
		endStep(steps, nil, target.setup.plan.Slug)
		steps.Start(labelStart, "")
	}
	if target.writeLink {
		saveLink(steps, dir, target.workspace.UID, deployment)
	}
	result := newFolderResult(target.workspace.Slug, deployment, &op, src)
	result.RumptyToml = applied
	return result, nil
}

func endStep(steps *term.Tasks, err error, detail string) {
	switch {
	case err == nil:
		steps.Finish(term.TaskDone, detail, 0)
	case errors.Is(err, context.Canceled):
		steps.Finish(term.TaskStopped, "", 0)
	default:
		steps.Finish(term.TaskFailed, "", 0)
	}
}

func packAndUpload(ctx context.Context, rt *app.Runtime, steps *term.Tasks, dir string, listing *source.Listing, target *folderTarget) (sourceResult, error) {
	files := term.Plural(len(listing.Files), "file", "files")
	steps.Start(labelPrepare, files)
	archive, err := source.Pack(ctx, listing)
	if err != nil {
		endStep(steps, err, "")
		return sourceResult{}, err
	}
	defer archive.Remove()
	endStep(steps, nil, files+" · "+term.Bytes(archive.Size))

	req := &api.CreateDeploymentSourceRequest{SHA256: archive.SHA256, SizeBytes: archive.Size}
	if target.deployment != nil {
		req.Deployment = target.deployment.UID
	}
	if git := source.Git(ctx, dir); git != nil {
		req.Git = &api.DeploymentSourceGit{Branch: git.Branch, Commit: git.Commit, Dirty: git.Dirty}
	}
	steps.Start(labelUpload, term.Bytes(archive.Size))
	src, err := uploadArchive(ctx, rt, target.workspace.Slug, archive, req)
	detail := term.Bytes(archive.Size)
	if src.Reused {
		detail = "cache hit"
	}
	endStep(steps, err, detail)
	return src, err
}

func uploadArchive(ctx context.Context, rt *app.Runtime, workspace string, archive *source.Archive, req *api.CreateDeploymentSourceRequest) (sourceResult, error) {
	reg, err := rt.API().CreateDeploymentSource(ctx, workspace, req)
	if err != nil {
		return sourceResult{}, err
	}
	result := sourceResult{UID: reg.Source.UID, SHA256: archive.SHA256, SizeBytes: archive.Size, Reused: reg.Upload == nil}
	if result.Reused && reg.Source.Status == sourceStatusReady {
		return result, nil
	}
	if !result.Reused {
		if err := putArchive(ctx, rt, reg.Upload, archive); err != nil {
			return sourceResult{}, err
		}
	}
	src, err := rt.API().CompleteDeploymentSource(ctx, workspace, reg.Source.UID)
	if err != nil {
		return sourceResult{}, err
	}
	if src.UID != "" {
		result.UID = src.UID
	}
	return result, nil
}

func putArchive(ctx context.Context, rt *app.Runtime, upload *api.SourceUpload, archive *source.Archive) error {
	fh, err := os.Open(archive.Path)
	if err != nil {
		return err
	}
	defer fh.Close()
	return rt.API().UploadDeploymentSource(ctx, upload, fh, archive.Size)
}

func startDeploy(ctx context.Context, rt *app.Runtime, target *folderTarget, sourceUID, message string) (*api.Deployment, api.DeploymentOperation, error) {
	var op api.DeploymentOperation
	var err error
	if target.deployment != nil {
		op, err = deploySource(ctx, rt, target, sourceUID, message)
	} else {
		op, err = createDeployment(ctx, rt, target, sourceUID, message)
	}
	if err != nil {
		return nil, op, err
	}
	deployment := target.deployment
	if op.Deployment != nil && op.Deployment.UID != "" {
		deployment = op.Deployment
	}
	if deployment == nil {
		return nil, op, errors.New("the API did not return the new deployment; check with: rumpty deploy ls")
	}
	return deployment, op, nil
}

func deploySource(ctx context.Context, rt *app.Runtime, target *folderTarget, sourceUID, message string) (api.DeploymentOperation, error) {
	req := api.DeploySourceRequest{SourceUID: sourceUID, CommitMessage: strings.TrimSpace(message)}
	return rt.API().DeploySource(ctx, target.workspace.Slug, target.deployment.UID, req, api.NewIdempotencyKey())
}

func createDeployment(ctx context.Context, rt *app.Runtime, target *folderTarget, sourceUID, message string) (api.DeploymentOperation, error) {
	w := rt.ErrOut()
	if strings.TrimSpace(message) != "" {
		fmt.Fprintln(w, term.Muted(w, "--message is not saved for the first deploy, which creates the app"))
	}
	s := target.setup
	req := &api.CreateDeploymentRequest{Name: s.name, PlanSlug: s.plan.Slug, SourceUID: sourceUID, Port: s.port, DeployNow: true}
	return rt.API().CreateDeployment(ctx, target.workspace.Slug, req, createKey(target.workspace.UID, s.name, sourceUID))
}

func createWithoutDeploy(ctx context.Context, rt *app.Runtime, dir string, target *folderTarget, sourceUID string) error {
	w := rt.ErrOut()
	s := target.setup
	req := &api.CreateDeploymentRequest{Name: s.name, PlanSlug: s.plan.Slug, SourceUID: sourceUID, Port: s.port}
	op, err := rt.API().CreateDeployment(ctx, target.workspace.Slug, req, createKey(target.workspace.UID, s.name, sourceUID+"\x00staged"))
	if err != nil {
		return err
	}
	if op.Deployment == nil || op.Deployment.UID == "" {
		return errors.New("the API did not return the new deployment; check with: rumpty deploy ls")
	}
	target.deployment = op.Deployment
	if target.writeLink {
		saveLink(w, dir, target.workspace.UID, op.Deployment)
		target.writeLink = false
	}
	return nil
}

func createKey(workspaceUID, name, sourceUID string) string {
	sum := sha256.Sum256([]byte(workspaceUID + "\x00" + name + "\x00" + sourceUID))
	return createKeyPrefix + hex.EncodeToString(sum[:16])
}

func saveLink(w io.Writer, dir, workspaceUID string, deployment *api.Deployment) {
	if err := writeLink(dir, projectLink{Workspace: workspaceUID, Deployment: deployment.UID}); err != nil {
		fmt.Fprintln(w, term.Muted(w, "Could not save "+linkPath+": "+err.Error()))
		return
	}
	fmt.Fprintln(w, term.Muted(w, "Linked this folder to "+deployment.Slug+" in "+linkPath))
}

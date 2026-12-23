package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

const (
	tomlDocsURL       = "https://github.com/cloverworks-hq/rumpty-cli/blob/master/docs/rumpty-toml.md"
	defaultTargetRate = 100
	defaultHealthPath = "/"
	defaultDockerfile = "Dockerfile"
)

var errNotLinked = config.NewUsageError("this folder is not linked to a deployment; pass --deployment <name>")

type PullOptions struct {
	Deployment string
	Force      bool
	IncludeEnv bool
}

func ValidateToml(w io.Writer, target string) error {
	file, data, err := readTomlFile(target)
	if err != nil {
		return err
	}
	cfg, err := rumptytoml.Parse(data)
	if err != nil {
		return invalidToml(file, err, "")
	}
	fmt.Fprintln(w, term.Success(w, file+" is valid; it sets "+tomlSummary(tomlPlan(cfg))))
	return nil
}

func readTomlFile(target string) (string, []byte, error) {
	info, err := os.Stat(target)
	if err != nil {
		return "", nil, err
	}
	file := target
	if info.IsDir() {
		file = filepath.Join(target, rumptytoml.FileName)
	}
	linfo, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("%s has no %s; create one with rumpty init", target, rumptytoml.FileName)
	}
	if err != nil {
		return "", nil, err
	}
	if !linfo.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s must be a regular file, not a symlink or directory", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	return file, data, err
}

func Init(w io.Writer, dir string, force bool) error {
	if err := CheckFolder(dir); err != nil {
		return err
	}
	file := filepath.Join(dir, rumptytoml.FileName)
	if err := checkOverwrite(file, force); err != nil {
		return err
	}
	port, found := source.FindPort(dir)
	if err := writeTomlFile(file, starterToml(port, found), force); err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Wrote "+file))
	fmt.Fprintln(w, term.Muted(w, "Uncomment what you need; rumpty deploy applies it. Check it with: rumpty config validate"))
	return nil
}

func starterToml(port int, found bool) []byte {
	var b strings.Builder
	b.WriteString("# Deploy settings for this app, applied by rumpty deploy.\n")
	b.WriteString("# Every field is optional: a field left out keeps the value set in the console.\n")
	b.WriteString("# Reference: " + tomlDocsURL + "\n\n")
	b.WriteString("# root = \"apps/api\"\n\n")
	b.WriteString("# [build]\n# method = \"auto\"\n# command = \"npm run build\"\n")
	b.WriteString("# Dockerfile path relative to root; only with method = \"dockerfile\".\n# dockerfile = \"Dockerfile\"\n\n")
	if !found {
		port = 8080
	}
	b.WriteString("# [run]\n# port = " + strconv.Itoa(port) + "\n# command = \"npm start\"\n\n")
	b.WriteString("# [health]\n# path = \"/healthz\"\n\n")
	b.WriteString("# [scale]\n# min_instances = 1\n# max_instances = 3\n# requests_per_second_per_instance = 100\n# sleep_when_idle_minutes = 10\n\n")
	b.WriteString("# Plain, non-secret variables only. Set secrets with: rumpty deploy env set\n")
	b.WriteString("# [env]\n# NODE_ENV = \"production\"\n")
	return []byte(b.String())
}

func checkOverwrite(file string, force bool) error {
	if force {
		return nil
	}
	if _, err := os.Lstat(file); err == nil {
		return config.NewUsageError("%s already exists; pass --force to replace it", file)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func writeTomlFile(file string, data []byte, force bool) error {
	if !force {
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // G302,G304: rumpty.toml is committed with the project
		if errors.Is(err, fs.ErrExist) {
			return config.NewUsageError("%s already exists; pass --force to replace it", file)
		}
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".rumpty-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { //nolint:gosec // G302: rumpty.toml is committed with the project
		return err
	}
	return os.Rename(tmp.Name(), file) //nolint:gosec // G703: file is rumpty.toml in the folder the user named
}

func Pull(ctx context.Context, rt *app.Runtime, dir string, opts PullOptions) error {
	toStdout := dir == "-"
	if toStdout {
		dir = "."
	}
	if err := CheckFolder(dir); err != nil {
		return err
	}
	file := filepath.Join(dir, rumptytoml.FileName)
	if !toStdout {
		if err := checkOverwrite(file, opts.Force); err != nil {
			return err
		}
	}
	if err := rt.Config.ValidateForAuth(); err != nil {
		return config.NewUsageError("%v", err)
	}
	ws, deployment, err := pullTarget(ctx, rt, dir, opts.Deployment)
	if err != nil {
		return err
	}
	w := rt.ErrOut()
	var env map[string]string
	if opts.IncludeEnv {
		if env, err = plainEnv(ctx, rt, ws.Slug, &deployment); err != nil {
			return err
		}
	}
	data, err := renderToml(w, &deployment, env)
	if err != nil {
		return err
	}
	if toStdout {
		_, err := rt.Streams.Out.Write(data)
		return err
	}
	if err := writeTomlFile(file, data, opts.Force); err != nil {
		return err
	}
	fmt.Fprintln(w, term.Success(w, "Wrote "+file+" from "+deployment.Slug))
	return nil
}

func pullTarget(ctx context.Context, rt *app.Runtime, dir, ref string) (api.Workspace, api.Deployment, error) {
	spin := term.StartLoading(rt.ErrOut(), "Loading the deployment")
	defer spin.Stop()
	workspaces, err := rt.API().ListWorkspaces(ctx)
	if err != nil {
		return api.Workspace{}, api.Deployment{}, err
	}
	link, err := readLink(dir)
	if err != nil {
		return api.Workspace{}, api.Deployment{}, err
	}
	var flagWS *api.Workspace
	if rt.Config.WorkspaceSource() == config.WorkspaceFromFlag {
		ws, err := findWorkspace(workspaces, rt.Config.Workspace)
		if err != nil {
			return api.Workspace{}, api.Deployment{}, err
		}
		flagWS = &ws
	}
	var ws api.Workspace
	var uid string
	switch {
	case strings.TrimSpace(ref) != "":
		target, err := namedTarget(ctx, rt, ref, workspaces, flagWS, link)
		if err != nil {
			return api.Workspace{}, api.Deployment{}, err
		}
		ws, uid = target.workspace, target.deployment.UID
	case link != nil && (flagWS == nil || flagWS.UID == link.Workspace):
		if ws, err = findWorkspace(workspaces, link.Workspace); err != nil {
			return api.Workspace{}, api.Deployment{}, fmt.Errorf("this folder is linked (%s) to a deployment you can no longer access; pass --deployment <name>", linkPath)
		}
		uid = link.Deployment
	default:
		return api.Workspace{}, api.Deployment{}, errNotLinked
	}
	deployment, err := rt.API().GetDeployment(ctx, ws.Slug, uid)
	return ws, deployment, err
}

func plainEnv(ctx context.Context, rt *app.Runtime, workspace string, deployment *api.Deployment) (map[string]string, error) {
	vars, err := rt.API().ListDeploymentEnvVars(ctx, workspace, deployment.UID)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for i := range vars {
		if vars[i].IsSecret {
			continue
		}
		revealed, err := rt.API().RevealDeploymentEnvVar(ctx, workspace, deployment.UID, vars[i].UID)
		if err != nil {
			return nil, fmt.Errorf("reveal %s: %w", vars[i].Key, err)
		}
		env[vars[i].Key] = revealed.Value
	}
	return env, nil
}

type tomlWriter struct {
	w       io.Writer
	b       bytes.Buffer
	section string
}

func (t *tomlWriter) add(section string, lines ...string) {
	snippet := strings.Join(lines, "\n") + "\n"
	header := ""
	if section != "" {
		header = "[" + section + "]\n"
	}
	if _, err := rumptytoml.Parse([]byte(header + snippet)); err != nil {
		var list rumptytoml.Errors
		msg := err.Error()
		if errors.As(err, &list) && len(list) > 0 {
			msg = list[0].Message
		}
		fmt.Fprintln(t.w, term.Bold(t.w, "Warning: left out of "+rumptytoml.FileName+": "+msg))
		return
	}
	if section != t.section {
		t.b.WriteString("\n" + header)
		t.section = section
	}
	t.b.WriteString(snippet)
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func renderToml(w io.Writer, d *api.Deployment, env map[string]string) ([]byte, error) {
	t := &tomlWriter{w: w}
	t.b.WriteString("# Deploy settings pulled from " + d.Slug + ". Reference: " + tomlDocsURL + "\n")
	if root := cleanRoot(d.RootDirectory); root != "" {
		t.add("", "root = "+tomlString(root))
	}
	if build := buildLines(d); len(build) > 0 {
		t.add("build", build...)
	}
	if c := strings.TrimSpace(d.BuildCommand); c != "" {
		t.add("build", "command = "+tomlString(c))
	}
	if c := strings.TrimSpace(d.StartCommand); c != "" {
		t.add("run", "command = "+tomlString(c))
	}
	if d.Port > 0 {
		t.add("run", "port = "+strconv.Itoa(d.Port))
	}
	if p := strings.TrimSpace(d.HealthCheckPath); p != "" && p != defaultHealthPath {
		t.add("health", "path = "+tomlString(p))
	}
	if scale := scaleLines(d); len(scale) > 0 {
		t.add("scale", scale...)
	}
	for _, key := range envKeys(env) {
		t.add("env", key+" = "+tomlString(env[key]))
	}
	data := t.b.Bytes()
	if _, err := rumptytoml.Parse(data); err != nil {
		return nil, fmt.Errorf("the settings of %s don't make a valid %s: %w", d.Slug, rumptytoml.FileName, err)
	}
	return data, nil
}

func cleanRoot(root string) string {
	return strings.Trim(path.Clean("/"+strings.TrimSpace(root)), "/")
}

func buildLines(d *api.Deployment) []string {
	if d.DockerfilePath == nil || tomlBuildMethod(d.BuildMethod) != rumptytoml.MethodDockerfile {
		return nil
	}
	lines := []string{"method = " + tomlString(rumptytoml.MethodDockerfile)}
	if p := cleanDockerfile(*d.DockerfilePath); p != "" && p != defaultDockerfile {
		lines = append(lines, "dockerfile = "+tomlString(p))
	}
	return lines
}

func cleanDockerfile(p string) string {
	if p = strings.TrimSpace(p); p == "" {
		return ""
	}
	return path.Clean(p)
}

func scaleLines(d *api.Deployment) []string {
	var lines []string
	if d.MinReplicas > 1 {
		lines = append(lines, "min_instances = "+strconv.Itoa(d.MinReplicas))
	}
	if d.MaxReplicas > 1 {
		lines = append(lines, "max_instances = "+strconv.Itoa(d.MaxReplicas))
		if d.TargetRequestRate > 0 && d.TargetRequestRate != defaultTargetRate {
			lines = append(lines, "requests_per_second_per_instance = "+strconv.Itoa(d.TargetRequestRate))
		}
	}
	if d.ScaleToZeroEnabled && d.ScaleToZeroIdleMinutes > 0 && d.MinReplicas <= 1 {
		lines = append(lines, "sleep_when_idle_minutes = "+strconv.Itoa(d.ScaleToZeroIdleMinutes))
	}
	return lines
}

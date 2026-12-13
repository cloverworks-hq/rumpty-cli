package deploy

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const maxNameLength = 63

var errSetupCancelled = errors.New("cancelled; nothing was created")

type setupFlags struct {
	name      string
	workspace string
	plan      string
	port      int
	yes       bool
}

type setupDefaults struct {
	name      string
	workspace string
	port      int
}

type setupAnswers struct {
	name      string
	workspace api.Workspace
	plan      api.DeploymentPlan
	port      int
}

type prompter struct {
	in *bufio.Reader
	w  io.Writer
}

func newPrompter(in io.Reader, w io.Writer) *prompter {
	return &prompter{in: bufio.NewReader(in), w: w}
}

func (p *prompter) ask(label, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(p.w, "%s (%s): ", label, def)
	} else {
		fmt.Fprintf(p.w, "%s: ", label)
	}
	line, err := p.in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		fmt.Fprintln(p.w)
		return "", errSetupCancelled
	}
	if line = strings.TrimSpace(line); line == "" {
		return def, nil
	}
	return line, nil
}

func askSetup(p *prompter, interactive bool, flags *setupFlags, defaults *setupDefaults, workspaces []api.Workspace, plans []api.DeploymentPlan) (setupAnswers, error) {
	plans = availablePlans(plans)
	if len(plans) == 0 {
		return setupAnswers{}, errors.New("no deployment plans are available right now; try again later")
	}
	given, err := answersFromFlags(flags, workspaces, plans)
	if err != nil {
		return setupAnswers{}, err
	}
	if given.plan.Slug == "" && !interactive {
		return setupAnswers{}, config.NewUsageError("choose a plan with --plan; there is no terminal to ask on. Available plans:\n%s", planLines(plans))
	}
	answers, err := withDefaults(&given, defaults, workspaces, plans)
	if err != nil || flags.yes || !interactive {
		return answers, err
	}
	return askMissing(p, &given, &answers, workspaces, plans)
}

func answersFromFlags(flags *setupFlags, workspaces []api.Workspace, plans []api.DeploymentPlan) (setupAnswers, error) {
	answers := setupAnswers{name: slugify(flags.name), port: flags.port}
	var err error
	if flags.plan != "" {
		if answers.plan, err = findPlan(plans, flags.plan); err != nil {
			return setupAnswers{}, err
		}
	}
	if flags.workspace != "" {
		if answers.workspace, err = findWorkspace(workspaces, flags.workspace); err != nil {
			return setupAnswers{}, err
		}
	}
	if flags.name != "" && answers.name == "" {
		return setupAnswers{}, config.NewUsageError("--name needs at least one letter or digit")
	}
	return answers, nil
}

func withDefaults(given *setupAnswers, defaults *setupDefaults, workspaces []api.Workspace, plans []api.DeploymentPlan) (setupAnswers, error) {
	answers := *given
	if answers.name == "" {
		answers.name = defaults.name
	}
	if answers.workspace.UID == "" {
		if answers.workspace = defaultWorkspace(workspaces, defaults.workspace); answers.workspace.UID == "" {
			return setupAnswers{}, errors.New("you are not a member of any workspace")
		}
	}
	if answers.plan.Slug == "" {
		answers.plan = defaultPlan(plans)
	}
	if answers.port == 0 {
		answers.port = defaults.port
	}
	return answers, nil
}

func askMissing(p *prompter, given, defaults *setupAnswers, workspaces []api.Workspace, plans []api.DeploymentPlan) (setupAnswers, error) {
	answers := *defaults
	var err error
	if given.name == "" {
		if answers.name, err = askUntil(p, "Name", defaults.name, parseName); err != nil {
			return setupAnswers{}, err
		}
	}
	if given.workspace.UID == "" {
		findWS := func(s string) (api.Workspace, error) { return findWorkspace(workspaces, s) }
		if answers.workspace, err = askUntil(p, "Workspace", defaults.workspace.Slug, findWS); err != nil {
			return setupAnswers{}, err
		}
	}
	if given.plan.Slug == "" {
		fmt.Fprintln(p.w, "Plans:")
		fmt.Fprintln(p.w, planLines(plans))
		findP := func(s string) (api.DeploymentPlan, error) { return findPlan(plans, s) }
		if answers.plan, err = askUntil(p, "Plan", defaults.plan.Slug, findP); err != nil {
			return setupAnswers{}, err
		}
	}
	if given.port == 0 {
		if answers.port, err = askUntil(p, "Port", strconv.Itoa(defaults.port), parsePort); err != nil {
			return setupAnswers{}, err
		}
	}
	if err := confirmSetup(p, &answers); err != nil {
		return setupAnswers{}, err
	}
	return answers, nil
}

func confirmSetup(p *prompter, a *setupAnswers) error {
	answer, err := p.ask(fmt.Sprintf("Create %s in %s on %s (%s), port %d? [Y/n]", a.name, a.workspace.Slug, a.plan.Name, planPrice(&a.plan), a.port), "")
	if err != nil {
		return err
	}
	switch strings.ToLower(answer) {
	case "", "y", "yes":
		return nil
	}
	return errSetupCancelled
}

func askUntil[T any](p *prompter, label, def string, parse func(string) (T, error)) (T, error) {
	for {
		value, err := p.ask(label, def)
		if err != nil {
			var zero T
			return zero, err
		}
		parsed, err := parse(value)
		if err == nil {
			return parsed, nil
		}
		fmt.Fprintln(p.w, term.Error(p.w, err.Error()))
	}
}

func parseName(s string) (string, error) {
	if name := slugify(s); name != "" {
		return name, nil
	}
	return "", errors.New("use letters, digits and dashes")
}

func parsePort(s string) (int, error) {
	if port, err := strconv.Atoi(s); err == nil && source.ValidPort(port) {
		return port, nil
	}
	return 0, fmt.Errorf("enter a port between 1 and %d", source.MaxPort)
}

func availablePlans(plans []api.DeploymentPlan) []api.DeploymentPlan {
	out := make([]api.DeploymentPlan, 0, len(plans))
	for i := range plans {
		if plans[i].Available {
			out = append(out, plans[i])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].MonthlyPriceCents < out[j].MonthlyPriceCents })
	return out
}

func isFreePlan(p *api.DeploymentPlan) bool {
	return p.FreeAllowanceCount > 0 || p.MonthlyPriceCents <= 0
}

func defaultPlan(plans []api.DeploymentPlan) api.DeploymentPlan {
	for i := range plans {
		if isFreePlan(&plans[i]) {
			return plans[i]
		}
	}
	return plans[0]
}

func findPlan(plans []api.DeploymentPlan, ref string) (api.DeploymentPlan, error) {
	ref = strings.TrimSpace(ref)
	for i := range plans {
		if strings.EqualFold(plans[i].Slug, ref) || strings.EqualFold(plans[i].Name, ref) {
			return plans[i], nil
		}
	}
	return api.DeploymentPlan{}, config.NewUsageError("unknown plan %q. Available plans:\n%s", ref, planLines(plans))
}

func planLines(plans []api.DeploymentPlan) string {
	var b strings.Builder
	table := term.NewTable(&b, "PLAN", "NAME", "CPU", "MEMORY", "PRICE")
	for i := range plans {
		p := &plans[i]
		table.Row(p.Slug, p.Name, planCPU(p), planMemory(p.MemoryMiB), planPrice(p))
	}
	_ = table.Render()
	return strings.TrimRight(b.String(), "\n")
}

func planCPU(p *api.DeploymentPlan) string {
	cpu := strconv.Itoa(p.VCPU)
	if p.CPULimitMillis > 0 {
		cpu = strconv.FormatFloat(float64(p.CPULimitMillis)/1000, 'f', -1, 64)
	}
	return cpu + " vCPU"
}

func planMemory(mib int) string {
	if mib >= 1024 {
		return strconv.FormatFloat(float64(mib)/1024, 'f', -1, 64) + " GiB"
	}
	return strconv.Itoa(mib) + " MiB"
}

func planPrice(p *api.DeploymentPlan) string {
	if p.MonthlyPriceCents <= 0 {
		return "free"
	}
	return term.Amount(p.Currency, float64(p.MonthlyPriceCents)/100) + "/month"
}

func findWorkspace(workspaces []api.Workspace, ref string) (api.Workspace, error) {
	ref = strings.TrimSpace(ref)
	slugs := make([]string, 0, len(workspaces))
	for i := range workspaces {
		if workspaces[i].Slug == ref || workspaces[i].UID == ref {
			return workspaces[i], nil
		}
		slugs = append(slugs, workspaces[i].Slug)
	}
	if len(slugs) == 0 {
		return api.Workspace{}, fmt.Errorf("workspace %q not found; you are not a member of any workspace", ref)
	}
	return api.Workspace{}, fmt.Errorf("workspace %q not found; your workspaces: %s", ref, strings.Join(slugs, ", "))
}

func defaultWorkspace(workspaces []api.Workspace, current string) api.Workspace {
	if current != "" {
		if ws, err := findWorkspace(workspaces, current); err == nil {
			return ws
		}
	}
	for i := range workspaces {
		if workspaces[i].IsDefault {
			return workspaces[i]
		}
	}
	if len(workspaces) > 0 {
		return workspaces[0]
	}
	return api.Workspace{}
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > maxNameLength {
		out = strings.TrimRight(out[:maxNameLength], "-")
	}
	return out
}

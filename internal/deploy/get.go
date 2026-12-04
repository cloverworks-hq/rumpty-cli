package deploy

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	// recentRunCount is how many of the latest runs Get shows.
	recentRunCount = 5
	// activityDays is how many days of run counts Get shows.
	activityDays = 7
)

// Detail is a deployment with its most recent runs. It is the JSON shape of
// `deploy get`.
type Detail struct {
	api.Deployment
	RecentRuns []api.DeploymentRun         `json:"recent_runs"`
	Activity   []api.DeploymentActivityDay `json:"activity"`
}

// Get shows one deployment: its settings, previews and latest runs.
func Get(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading "+strings.TrimSpace(ref))
	defer spin.Stop()
	found, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	d, err := rt.API().GetDeployment(ctx, workspace, found.UID)
	if err != nil {
		return err
	}
	runs, err := rt.API().ListRecentDeploymentRuns(ctx, workspace, found.UID, recentRunCount)
	if err != nil {
		return err
	}
	activity, err := rt.API().GetDeploymentActivity(ctx, workspace, found.UID, activityDays)
	if err != nil {
		return err
	}
	spin.Stop()
	if len(runs) > recentRunCount {
		runs = runs[:recentRunCount]
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, Detail{Deployment: d, RecentRuns: runs, Activity: activity})
	}

	field := func(label, value string) {
		if value == "" {
			value = "-"
		}
		fmt.Fprintf(w, "%-16s%s\n", label+":", value)
	}
	url := d.PublicURL
	if url == "" {
		url = d.DefaultPublicURL
	}
	field("Name", d.Name)
	field("Slug", d.Slug)
	field("UID", d.UID)
	field("Status", term.StatusBadge(w, statusText(&d)))
	field("URL", url)
	field("Custom domain", d.CustomDomain)
	field("Plan", planText(&d))
	field("Replicas", replicasText(&d))
	field("Scale to zero", scaleToZeroText(&d))
	field("Repository", d.GitRepoFullName)
	field("Branch", d.Branch)
	field("App type", d.AppType)
	field("Build", d.BuildMethod)
	field("Port", portText(d.Port))
	field("Auto deploy", onOff(d.AutoDeployEnabled))
	if d.EnvChangesPending {
		field("Env changes", envChangesText(&d))
	}
	field("Created", formatTime(d.CreatedAt, "2006-01-02 15:04"))
	if d.LastFailure != "" {
		field("Last failure", d.LastFailure)
	}
	if c := d.Crashloop; c != nil {
		field("Crash loop", strings.TrimSpace(c.State+" "+c.Reason))
	}

	fmt.Fprintln(w)
	if len(runs) == 0 {
		fmt.Fprintln(w, "No deploys yet.")
	} else if err := renderRuns(w, runs); err != nil {
		return err
	}

	fmt.Fprintln(w)
	if len(activity) == 0 {
		fmt.Fprintf(w, "No runs in the last %d days.\n", activityDays)
	} else {
		days := term.NewTable(w, "DAY", "RUNS", "SUCCEEDED", "FAILED")
		for i := range activity {
			a := &activity[i]
			days.Row(a.Date, fmt.Sprint(a.Count), fmt.Sprint(a.Succeeded), fmt.Sprint(a.Failed))
		}
		if err := days.Render(); err != nil {
			return err
		}
	}

	if len(d.Previews) > 0 {
		fmt.Fprintln(w)
		table := term.NewTable(w, "PR", "BRANCH", "STATUS", "URL")
		for i := range d.Previews {
			p := &d.Previews[i]
			table.Row(fmt.Sprintf("#%d", p.PRNumber), p.Branch, term.StatusBadge(w, p.Status), p.PublicURL)
		}
		return table.Render()
	}
	return nil
}

func planText(d *api.Deployment) string {
	name := d.PlanName
	if name == "" {
		name = d.PlanSlug
	}
	if name == "" {
		return ""
	}
	if d.CPULimitMillis > 0 && d.MemoryMiB > 0 {
		return fmt.Sprintf("%s (%s, %d MiB)", name, cpuText(d.CPULimitMillis), d.MemoryMiB)
	}
	return name
}

func cpuText(millis int64) string {
	return strconv.FormatFloat(float64(millis)/1000, 'f', -1, 64) + " vCPU"
}

// replicasText says how many replicas run now and, when the API says it, the
// size the app is configured for. current_replicas is that configured size: it
// stays put while an app is asleep, so it is only the running count on API
// versions that do not send running_replicas.
func replicasText(d *api.Deployment) string {
	if d.MaxReplicas == 0 && d.CurrentReplicas == 0 && d.RunningReplicas == nil {
		return ""
	}
	if d.RunningReplicas == nil {
		s := fmt.Sprintf("%d running", d.CurrentReplicas)
		if d.MaxReplicas > 0 {
			s += fmt.Sprintf(" (min %d, max %d)", d.MinReplicas, d.MaxReplicas)
		}
		return s
	}
	return fmt.Sprintf("%d running (size %d, min %d, max %d)", *d.RunningReplicas, d.CurrentReplicas, d.MinReplicas, d.MaxReplicas)
}

func scaleToZeroText(d *api.Deployment) string {
	if !d.ScaleToZeroEnabled {
		return "off"
	}
	if d.ScaleToZeroIdleMinutes > 0 {
		return fmt.Sprintf("on (%dm idle)", d.ScaleToZeroIdleMinutes)
	}
	return "on"
}

// envChangesText tells the user what staged environment changes need.
func envChangesText(d *api.Deployment) string {
	redeploy := "run rumpty deploy redeploy " + d.Slug
	if d.EnvChangesRequireBuild {
		return "pending, a rebuild is needed, " + redeploy
	}
	return "pending, " + redeploy
}

func portText(p int) string {
	if p == 0 {
		return ""
	}
	return fmt.Sprint(p)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

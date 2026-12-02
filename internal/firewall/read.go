package firewall

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// List prints the workspace's firewall policies.
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Loading firewall policies")
	policies, err := rt.API().ListFirewallPolicies(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, policies)
	}
	if len(policies) == 0 {
		fmt.Fprintln(w, "No firewall policies.")
		return nil
	}

	table := term.NewTable(w, "NAME", "SLUG", "DEFAULT", "RULES", "ATTACHED")
	for i := range policies {
		p := &policies[i]
		table.Row(p.Name, p.Slug, yesNo(p.IsDefault), fmt.Sprint(len(p.Rules)), fmt.Sprint(len(p.AttachedResources)))
	}
	if err := table.Render(); err != nil {
		return err
	}
	term.Summary(w, term.Plural(len(policies), "policy", "policies"))
	return nil
}

// Get prints one firewall policy with its rules and what it is attached to.
func Get(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)

	spin := term.StartLoading(rt.ErrOut(), "Finding firewall policy")
	policies, err := rt.API().ListFirewallPolicies(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}
	target, err := findPolicy(policies, ref, workspace)
	if err != nil {
		return err
	}

	spin = term.StartLoading(rt.ErrOut(), "Loading "+target.Name)
	policy, err := rt.API().GetFirewallPolicy(ctx, workspace, target.UID)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, policy)
	}

	field := func(label, value string) {
		if value == "" {
			value = "-"
		}
		fmt.Fprintf(w, "%-13s%s\n", label+":", value)
	}
	field("Name", policy.Name)
	field("Slug", policy.Slug)
	field("UID", policy.UID)
	field("Default", yesNo(policy.IsDefault))
	field("Description", policy.Description)

	fmt.Fprintln(w)
	if len(policy.Rules) == 0 {
		fmt.Fprintln(w, "No rules.")
	} else {
		rules := term.NewTable(w, "RULE", "DIRECTION", "SOURCE", "DESCRIPTION")
		for i := range policy.Rules {
			r := &policy.Rules[i]
			rules.Row(describeRule(r), r.Direction, r.CIDR, dash(r.Description))
		}
		if err := rules.Render(); err != nil {
			return err
		}
	}

	fmt.Fprintln(w)
	if len(policy.AttachedResources) == 0 {
		fmt.Fprintln(w, "Not attached to anything.")
		return nil
	}
	attached := term.NewTable(w, "TYPE", "NAME", "STATUS")
	for i := range policy.AttachedResources {
		a := &policy.AttachedResources[i]
		attached.Row(a.ResourceType, dash(a.Resource.Name), dash(a.Resource.Status))
	}
	return attached.Render()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

package vm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func ListDomains(ctx context.Context, rt *app.Runtime, ref string, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading custom domains for "+ref)
	defer spin.Stop()
	target, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	domains, err := rt.API().ListVMCustomDomains(ctx, workspace, target.UID)
	if err != nil {
		return fmt.Errorf("list custom domains for %s: %w", target.Slug, err)
	}
	spin.Stop()
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, domains)
	}
	if len(domains) == 0 {
		_, err := fmt.Fprintf(w, "No custom domains for %s.\n", target.Slug)
		return err
	}

	table := term.NewTable(w, "DOMAIN", "STATUS", "TXT NAME", "TXT VALUE", "LAST ERROR")
	for i := range domains {
		domain := &domains[i]
		var txtName, txtValue, lastError string
		if domain.Status == api.DomainStatusPending || domain.Status == api.DomainStatusFailed {
			txtName, txtValue = ownershipRecord(domain)
		}
		if domain.Status == api.DomainStatusFailed {
			lastError = domain.LastError
		}
		table.Row(
			domain.DomainName,
			term.StatusBadge(w, orDash(domain.Status)),
			orDash(txtName),
			orDash(txtValue),
			orDash(lastError),
		)
	}
	if err := table.Render(); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, term.Muted(w, term.Plural(len(domains), "domain", "domains"))); err != nil {
		return err
	}
	for i := range domains {
		domain := &domains[i]
		if len(domain.DNSRecords) == 0 || (domain.Status != api.DomainStatusPending && domain.Status != api.DomainStatusFailed) {
			continue
		}
		if _, err := fmt.Fprintf(w, "\n%s needs these DNS records:\n%s\n", domain.DomainName, recordLines(&target, domain)); err != nil {
			return err
		}
	}
	return nil
}

func ownershipRecord(domain *api.VMCustomDomain) (string, string) {
	for _, record := range domain.DNSRecords {
		if record.Type == "TXT" {
			return record.Name, record.Value
		}
	}
	return "rumpty-challenge." + domain.DomainName, domain.VerificationTXT
}

func recordLines(target *api.VM, domain *api.VMCustomDomain) string {
	lines := make([]string, 0, len(domain.DNSRecords))
	for _, record := range domain.DNSRecords {
		value := record.Value
		if value == "" && record.Purpose == "routing" {
			value = appHost(target.AppURL)
		}
		if value == "" {
			value = "(shows once the VM has a public address; run rumpty vm domain ls again)"
		}
		lines = append(lines, fmt.Sprintf("  %-5s %s   %s", record.Type, record.Name, value))
	}
	return strings.Join(lines, "\n")
}

// findDomain picks the VM's custom domain whose name (any case) or uid is ref.
func findDomain(domains []api.VMCustomDomain, ref, vmSlug string) (*api.VMCustomDomain, error) {
	ref = strings.TrimSpace(ref)
	for i := range domains {
		if domains[i].UID == ref || strings.EqualFold(domains[i].DomainName, ref) {
			return &domains[i], nil
		}
	}
	return nil, fmt.Errorf("no custom domain %q on %s; list them with: rumpty vm domain ls %s", ref, vmSlug, vmSlug)
}

// lookupDomain finds the VM and one of its custom domains.
func lookupDomain(ctx context.Context, rt *app.Runtime, vmRef, domainRef string) (*api.VM, *api.VMCustomDomain, error) {
	target, err := Find(ctx, rt, vmRef)
	if err != nil {
		return nil, nil, err
	}
	domains, err := rt.API().ListVMCustomDomains(ctx, strings.TrimSpace(rt.Config.Workspace), target.UID)
	if err != nil {
		return nil, nil, fmt.Errorf("list custom domains for %s: %w", target.Slug, err)
	}
	domain, err := findDomain(domains, domainRef, target.Slug)
	if err != nil {
		return nil, nil, err
	}
	return &target, domain, nil
}

// VerifyDomain checks a custom domain's DNS and, when it is right, waits for
// the domain to go live. When it is not, it says which records to add.
func VerifyDomain(ctx context.Context, rt *app.Runtime, vmRef, domainRef string) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+vmRef)
	defer func() { spin.Stop() }()

	target, domain, err := lookupDomain(ctx, rt, vmRef, domainRef)
	if err != nil {
		return err
	}
	spin.Update("Checking DNS for " + domain.DomainName)
	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().VerifyVMCustomDomain(ctx, workspace, target.UID, domain.UID, api.NewIdempotencyKey())
	if err != nil {
		spin.Stop()
		// The error printer shows only the API's message, so print the
		// records here.
		fmt.Fprintln(w, dnsHint(target, domain))
		return err
	}
	if !result.IsCompleted && strings.TrimSpace(result.OperationID) != "" {
		spin.Update("Putting " + domain.DomainName + " live")
		wait := operationWait{
			timeout: fmt.Errorf("timed out waiting for %s to go live on %s", domain.DomainName, target.Slug),
			failed:  fmt.Errorf("failed to put %s live on %s", domain.DomainName, target.Slug),
			still: app.StillRunning{
				What:  fmt.Sprintf("%s is still going live on %s", domain.DomainName, target.Slug),
				Check: "rumpty vm domain ls " + target.Slug,
			},
		}
		if err := waitForOperation(ctx, rt, result.OperationID, wait, spin); err != nil {
			return err
		}
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Verified %s; it now serves %s", domain.DomainName, target.Slug)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

// dnsHint lists the DNS records a custom domain needs.
func dnsHint(target *api.VM, domain *api.VMCustomDomain) string {
	lines := []string{"Add these DNS records, then run this again:"}
	if len(domain.DNSRecords) > 0 {
		return strings.Join(append(lines, recordLines(target, domain)), "\n")
	}
	if domain.VerificationTXT != "" {
		lines = append(lines, fmt.Sprintf("  TXT   rumpty-challenge.%s   %s", domain.DomainName, domain.VerificationTXT))
	}
	if host := appHost(target.AppURL); host != "" {
		lines = append(lines, fmt.Sprintf("  CNAME %s   %s", domain.DomainName, host))
	}
	return strings.Join(lines, "\n")
}

func appHost(appURL string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(appURL), "https://"), "http://")
	return strings.TrimSuffix(host, "/")
}

// DeleteDomain removes a custom domain from a VM after confirming, unless yes
// is set. Without a terminal it refuses unless yes is set.
func DeleteDomain(ctx context.Context, rt *app.Runtime, vmRef, domainRef string, yes bool) error {
	w := rt.ErrOut()
	started := time.Now()
	spin := term.StartSpinner(w, "Finding "+vmRef)
	defer func() { spin.Stop() }()

	target, domain, err := lookupDomain(ctx, rt, vmRef, domainRef)
	if err != nil {
		return err
	}
	if !yes {
		spin.Stop()
		if !rt.Streams.InputIsTerminal() {
			return fmt.Errorf("refusing to remove %s from %s without confirmation; pass --yes to skip the prompt", domain.DomainName, target.Slug)
		}
		confirmed, err := term.Confirm(rt.Streams.In, w,
			fmt.Sprintf("Remove %s from %s? It stops serving the VM", domain.DomainName, target.Slug))
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(w, term.Muted(w, "Cancelled"))
			return nil
		}
		spin = term.StartSpinner(w, "Removing "+domain.DomainName)
	} else {
		spin.Update("Removing " + domain.DomainName)
	}

	workspace := strings.TrimSpace(rt.Config.Workspace)
	result, err := rt.API().DeleteVMCustomDomain(ctx, workspace, target.UID, domain.UID, api.NewIdempotencyKey())
	if err != nil {
		return fmt.Errorf("remove %s from %s: %w", domain.DomainName, target.Slug, err)
	}
	if !result.IsCompleted {
		spin.Update("Waiting for " + domain.DomainName + " to be removed")
		still := app.StillRunning{
			What:  fmt.Sprintf("%s is still being removed from %s", domain.DomainName, target.Slug),
			Check: "rumpty vm domain ls " + target.Slug,
		}
		err := rt.Wait(ctx, spin, still, func(ctx context.Context) error {
			return waitForDomainGone(ctx, rt, target, domain)
		})
		if err != nil {
			return err
		}
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Removed %s from %s", domain.DomainName, target.Slug)+
		term.Muted(w, " ("+term.Elapsed(time.Since(started))+")")))
	return nil
}

// waitForDomainGone polls the VM's custom domains until domain is no longer
// listed. The list is what users see, so it is a sturdier signal than the
// removal operation's status.
func waitForDomainGone(ctx context.Context, rt *app.Runtime, target *api.VM, domain *api.VMCustomDomain) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)
	deadline := time.Now().Add(exposePollTimeout)
	ticker := time.NewTicker(exposePollInterval)
	defer ticker.Stop()
	for {
		domains, err := rt.API().ListVMCustomDomains(ctx, workspace, target.UID)
		if err != nil {
			return fmt.Errorf("check custom domains for %s: %w", target.Slug, err)
		}
		if _, err := findDomain(domains, domain.UID, target.Slug); err != nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s to be removed from %s", domain.DomainName, target.Slug)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// AddDomain attaches a custom domain to a VM and prints the DNS records to
// create before running verify.
func AddDomain(ctx context.Context, rt *app.Runtime, vmRef, domainName string, format term.OutputFormat) error {
	spin := term.StartSpinner(rt.ErrOut(), "Finding "+vmRef)
	defer func() { spin.Stop() }()
	target, err := Find(ctx, rt, vmRef)
	if err != nil {
		return err
	}
	spin.Update("Adding " + domainName)
	domain, err := rt.API().AddVMCustomDomain(ctx, strings.TrimSpace(rt.Config.Workspace), target.UID, strings.TrimSpace(domainName))
	if err != nil {
		return fmt.Errorf("add %s to %s: %w", domainName, target.Slug, err)
	}
	spin.Stop()

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, domain)
	}
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Added %s to %s", domain.DomainName, target.Slug)))
	fmt.Fprintln(w, strings.Replace(dnsHint(&target, &domain), ", then run this again:", ":", 1))
	fmt.Fprintf(w, "Then run: rumpty vm domain verify %s %s\n", target.Slug, domain.DomainName)
	return nil
}

package billing

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Overview is the JSON shape of `rumpty billing`.
type Overview struct {
	Wallet  api.Wallet         `json:"wallet"`
	Summary api.BillingSummary `json:"summary"`
}

// Show prints the wallet balance and this billing cycle's usage and charges.
func Show(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.ErrOut(), "Loading billing")
	defer spin.Stop()
	wallet, err := rt.API().GetWallet(ctx)
	if err != nil {
		return err
	}
	summary, err := rt.API().GetBillingSummary(ctx)
	if err != nil {
		return err
	}
	spin.Stop()

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, Overview{Wallet: wallet, Summary: summary})
	}

	field := func(label, value string) {
		fmt.Fprintf(w, "%-16s%s\n", label+":", value)
	}
	field("Balance", term.Amount(wallet.DisplayCurrency, float64(wallet.DisplayBalanceMinor)/100))
	field("Billing cycle", cycleText(&summary.CurrentCycle))
	field("Charges so far", money(summary.TotalAmountMicros, &summary))
	field("Current rate", rateText(&summary))

	if len(summary.CurrentResources) > 0 {
		fmt.Fprintln(w)
		table := term.NewTable(w, "BILLABLE NOW", "PLAN", "COUNT", "HOURLY", "MONTHLY")
		for i := range summary.CurrentResources {
			c := &summary.CurrentResources[i]
			hourly, monthly := prices(c.ResourceType, c.HourlyAmountMicros, c.MonthlyAmountCents*10_000, &summary)
			table.Row(label(c.ResourceType), planLabel(c.ResourceType, c.PlanSlug, c.PlanName),
				term.Thousands(int64(c.ResourceCount)), hourly, monthly)
		}
		if err := table.Render(); err != nil {
			return err
		}
	}

	if len(summary.Breakdown) > 0 {
		fmt.Fprintln(w)
		table := term.NewTable(w, "THIS CYCLE", "METRIC", "USAGE", "CHARGED")
		for i := range summary.Breakdown {
			b := &summary.Breakdown[i]
			table.Row(label(b.ResourceType), b.Metric, quantity(b.Quantity)+" "+label(b.Unit), money(b.AmountMicros, &summary))
		}
		if err := table.Render(); err != nil {
			return err
		}
	}

	if len(summary.FreeAllowances) > 0 {
		fmt.Fprintln(w)
		table := term.NewTable(w, "FREE ALLOWANCE", "PLAN", "USED", "INCLUDED", "REMAINING")
		for i := range summary.FreeAllowances {
			a := &summary.FreeAllowances[i]
			table.Row(label(a.ResourceType), a.PlanName, term.Thousands(a.Used), term.Thousands(a.Included), term.Thousands(a.Remaining))
		}
		if err := table.Render(); err != nil {
			return err
		}
	}
	return nil
}

func cycleText(c *api.BillingCycle) string {
	start, errStart := time.Parse(time.RFC3339, c.StartsAt)
	end, errEnd := time.Parse(time.RFC3339, c.EndsAt)
	if errStart != nil || errEnd != nil {
		return "-"
	}
	return start.Format("Jan 2") + " to " + end.Format("Jan 2")
}

// rateText shows what everything billable right now costs per hour and month.
func rateText(s *api.BillingSummary) string {
	if s.CurrentResourceCount == 0 {
		return "nothing billable right now"
	}
	count := term.Plural(s.CurrentResourceCount, "resource", "resources")
	if s.CurrentHourlyAmountMicros == 0 && s.CurrentMonthlyAmountCents == 0 {
		kind := "free"
		if allStorage(s.CurrentResources) {
			kind = "by usage"
		}
		return fmt.Sprintf("%s (%s)", kind, count)
	}
	return fmt.Sprintf("%s/hour, %s/month (%s)",
		money(s.CurrentHourlyAmountMicros, s), money(s.CurrentMonthlyAmountCents*10_000, s), count)
}

func allStorage(rs []api.CurrentResources) bool {
	for i := range rs {
		if !storageTypes[rs[i].ResourceType] {
			return false
		}
	}
	return len(rs) > 0
}

// money formats an amount held in micros of the base currency (USD) in the
// currency to display.
func money(micros int64, s *api.BillingSummary) string {
	rate := s.ExchangeRate
	if rate == 0 {
		rate = 1
	}
	return term.Amount(s.DisplayCurrency, float64(micros)/1e6*rate)
}

// prices formats the hourly and monthly price of a row. When both are zero
// they read "free", or "by usage" for storage.
func prices(resourceType string, hourlyMicros, monthlyMicros int64, s *api.BillingSummary) (hourly, monthly string) {
	if hourlyMicros == 0 && monthlyMicros == 0 {
		l := priceLabel(resourceType)
		return l, l
	}
	return money(hourlyMicros, s), money(monthlyMicros, s)
}

// quantity formats a usage amount. A small amount such as 0.0006 keeps four
// decimals instead of rounding to 0.00.
func quantity(q float64) string {
	if q != 0 && math.Abs(q) < 0.01 {
		return term.Decimal(q, 4)
	}
	return term.Decimal(q, 2)
}

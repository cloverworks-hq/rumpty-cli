package plans

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
)

// Kind is a kind of compute that has plans.
type Kind string

// The kinds --type accepts.
const (
	KindAll Kind = "all"
	KindVM  Kind = "vm"
	KindApp Kind = "app"
	KindDB  Kind = "db"
)

// Types are the values --type accepts.
var Types = []string{string(KindAll), string(KindVM), string(KindApp), string(KindDB)}

const (
	baseCurrency      = "USD"
	freePrice         = "free"
	emptyCell         = "-"
	ephemeralPlanKind = "ephemeral"
	componentPlanSlug = "deploy-backing"

	centsPerUnit      = 100
	microsPerUnit     = 1_000_000
	microsPerCent     = microsPerUnit / centsPerUnit
	millicoresPerCore = 1000
	mibPerGiB         = 1024
	gibPerTiB         = 1024
	minutesPerHour    = 60
	minutesPerDay     = 24 * minutesPerHour

	appLoginHint       = "Run rumpty login to see app plans."
	trialNote          = "trial"
	trialRuntimeNote   = "trial, deleted after %s"
	freeAppNote        = "free, sleeps when idle, %d per account"
	signedOutRateNote  = "Prices in USD. Run rumpty login to see them in your billing currency."
	walletFailRateNote = "Prices in USD: could not load your billing currency (%v)."
)

// Catalog is the JSON shape of `rumpty plans --type all`. Prices stay in US
// cents and micros as the API returns them; multiply by ExchangeRate for
// DisplayCurrency.
type Catalog struct {
	DisplayCurrency string               `json:"display_currency"`
	ExchangeRate    float64              `json:"exchange_rate"`
	VM              []api.Plan           `json:"vm"`
	App             []api.DeploymentPlan `json:"app"`
	DB              []api.DatabasePlan   `json:"db"`
	Errors          map[Kind]string      `json:"errors,omitempty"`
	Notes           map[Kind]string      `json:"notes,omitempty"`
}

type rate struct {
	currency string
	perUSD   float64
}

var usd = rate{currency: baseCurrency, perUSD: 1}

type result struct {
	catalog  Catalog
	rate     rate
	rateNote string
	failed   []error
	lists    int
	appLogin bool
}

type section struct {
	kind   Kind
	title  string
	noun   string
	render func(io.Writer, *result) error
}

var sections = []section{
	{kind: KindVM, title: "Virtual machines (rumpty vm create --plan)", noun: "VM", render: vmTable},
	{kind: KindApp, title: "Apps (rumpty deploy --plan)", noun: "app", render: appTable},
	{kind: KindDB, title: "Databases (rumpty db create --plan)", noun: "database", render: dbTable},
}

func (k Kind) includes(other Kind) bool {
	return k == KindAll || k == other
}

// Show lists the plans of every kind of compute, or only those of one kind
// when input is vm, app or db. With JSON output and no kind it prints the VM
// plans, as it did before app and database plans were added.
func Show(ctx context.Context, rt *app.Runtime, input string, format term.OutputFormat) error {
	kind, err := parseKind(input, format)
	if err != nil {
		return err
	}
	authErr := rt.Config.ValidateForAuth()
	if kind == KindApp && authErr != nil {
		return config.NewUsageError("%v", authErr)
	}
	signedIn := authErr == nil
	jsonOut := format == term.OutputJSON
	withRate := !jsonOut || kind == KindAll

	spin := term.StartLoading(rt.ErrOut(), "Loading plans")
	res := fetch(ctx, rt, kind, withRate, signedIn)
	spin.Stop()

	if len(res.failed) > 0 && (kind != KindAll || len(res.failed) == res.lists) {
		return errors.Join(res.failed...)
	}
	w := rt.Streams.Out
	if jsonOut {
		return writeJSON(w, kind, &res)
	}
	if res.rateNote != "" {
		fmt.Fprintln(rt.ErrOut(), res.rateNote)
	}
	if err := writeTables(w, kind, &res); err != nil {
		return err
	}
	if res.rate.currency != baseCurrency {
		fmt.Fprintf(w, "\nPrices in %s at today's rate, %s to $1.\n", res.rate.currency, term.Amount(res.rate.currency, res.rate.perUSD))
	}
	if len(res.failed) > 0 {
		return &cmdutil.ExitError{Code: 1, Err: errors.Join(res.failed...)}
	}
	return nil
}

func parseKind(input string, format term.OutputFormat) (Kind, error) {
	kind := Kind(strings.ToLower(strings.TrimSpace(input)))
	switch {
	case kind == "" && format == term.OutputJSON:
		return KindVM, nil
	case kind == "":
		return KindAll, nil
	case slices.Contains(Types, string(kind)):
		return kind, nil
	}
	return "", config.NewUsageError("invalid --type %q: must be one of %s", input, strings.Join(Types, ", "))
}

func writeJSON(w io.Writer, kind Kind, res *result) error {
	switch kind {
	case KindVM:
		return term.WriteJSON(w, res.catalog.VM)
	case KindApp:
		return term.WriteJSON(w, res.catalog.App)
	case KindDB:
		return term.WriteJSON(w, res.catalog.DB)
	}
	if err := term.WriteJSON(w, res.catalog); err != nil {
		return err
	}
	return errors.Join(res.failed...)
}

func writeTables(w io.Writer, kind Kind, res *result) error {
	first := true
	for _, s := range sections {
		if !kind.includes(s.kind) {
			continue
		}
		if !first {
			fmt.Fprintln(w)
		}
		first = false
		fmt.Fprintln(w, term.Bold(w, s.title))
		if msg, ok := res.sectionMessage(s); ok {
			fmt.Fprintln(w, msg)
			continue
		}
		if err := s.render(w, res); err != nil {
			return err
		}
	}
	return nil
}

func (res *result) sectionMessage(s section) (string, bool) {
	if s.kind == KindApp && res.appLogin {
		return appLoginHint, true
	}
	if _, failed := res.catalog.Errors[s.kind]; failed {
		return fmt.Sprintf("Could not load %s plans.", s.noun), true
	}
	if res.count(s.kind) == 0 {
		return fmt.Sprintf("No %s plans are available right now.", s.noun), true
	}
	return "", false
}

func (res *result) count(kind Kind) int {
	switch kind {
	case KindVM:
		return len(res.catalog.VM)
	case KindApp:
		return len(res.catalog.App)
	case KindDB:
		return len(res.catalog.DB)
	}
	return 0
}

func fetch(ctx context.Context, rt *app.Runtime, kind Kind, withRate, signedIn bool) result {
	res := result{rate: usd, appLogin: !signedIn}
	client := rt.API()
	errs := map[Kind]error{}
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		wallet    api.Wallet
		walletErr error
	)
	load := func(k Kind, list func() error) {
		res.lists++
		wg.Go(func() {
			if err := list(); err != nil {
				mu.Lock()
				errs[k] = err
				mu.Unlock()
			}
		})
	}
	if kind.includes(KindVM) {
		load(KindVM, func() (err error) { res.catalog.VM, err = client.ListPlans(ctx); return err })
	}
	if (kind == KindAll && signedIn) || kind == KindApp {
		load(KindApp, func() (err error) { res.catalog.App, err = client.ListDeploymentPlans(ctx); return err })
	}
	if kind.includes(KindDB) {
		load(KindDB, func() (err error) { res.catalog.DB, err = client.ListDatabasePlans(ctx); return err })
	}
	if withRate && signedIn {
		wg.Go(func() { wallet, walletErr = client.GetWallet(ctx) })
	}
	wg.Wait()

	if kind == KindAll && isAuthError(errs[KindApp]) {
		delete(errs, KindApp)
		res.appLogin = true
		res.lists--
	}
	res.catalog.VM = filter(res.catalog.VM, func(p *api.Plan) bool { return p.Available })
	res.catalog.App = filter(res.catalog.App, func(p *api.DeploymentPlan) bool { return p.Available && p.Slug != componentPlanSlug })
	res.catalog.DB = filter(res.catalog.DB, func(p *api.DatabasePlan) bool { return p.Available })
	for _, s := range sections {
		err, ok := errs[s.kind]
		if !ok {
			continue
		}
		if res.catalog.Errors == nil {
			res.catalog.Errors = map[Kind]string{}
		}
		res.catalog.Errors[s.kind] = err.Error()
		res.failed = append(res.failed, fmt.Errorf("could not load %s plans: %w", s.noun, err))
	}
	if kind == KindAll && res.appLogin {
		res.catalog.Notes = map[Kind]string{KindApp: appLoginHint}
	}
	res.rate, res.rateNote = displayRate(withRate, signedIn, wallet, walletErr)
	res.catalog.DisplayCurrency = res.rate.currency
	res.catalog.ExchangeRate = res.rate.perUSD
	return res
}

func displayRate(withRate, signedIn bool, wallet api.Wallet, walletErr error) (rate, string) {
	switch {
	case !withRate:
		return usd, ""
	case !signedIn:
		return usd, signedOutRateNote
	case walletErr != nil:
		return usd, fmt.Sprintf(walletFailRateNote, walletErr)
	}
	display := currencyCode(wallet.DisplayCurrency)
	if wallet.ExchangeRate > 0 && display != "" && isUSD(wallet.Currency) {
		return rate{currency: display, perUSD: wallet.ExchangeRate}, ""
	}
	return usd, ""
}

func isAuthError(err error) bool {
	var apiErr *api.Error
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden)
}

func filter[T any](items []T, keep func(*T) bool) []T {
	out := make([]T, 0, len(items))
	for i := range items {
		if keep(&items[i]) {
			out = append(out, items[i])
		}
	}
	return out
}

func vmTable(w io.Writer, res *result) error {
	table := term.NewTable(w, "PLAN", "VCPU", "MEMORY", "DISK", "EGRESS", "HOURLY", "MONTHLY", "NOTE")
	for i := range res.catalog.VM {
		p := &res.catalog.VM[i]
		hourly, monthly := res.rate.prices(p.Currency, p.HourlyPriceMicros, p.MonthlyPriceCents)
		table.Row(term.Bold(w, p.Slug), strconv.Itoa(p.VCPU), memory(p.MemoryMiB), gib(p.DiskGiB), gib(p.EgressGiB), hourly, monthly, vmNote(p))
	}
	return table.Render()
}

func vmNote(p *api.Plan) string {
	if p.Kind != ephemeralPlanKind {
		return ""
	}
	if p.DefaultRuntimeMin <= 0 {
		return trialNote
	}
	return fmt.Sprintf(trialRuntimeNote, duration(p.DefaultRuntimeMin))
}

func appTable(w io.Writer, res *result) error {
	table := term.NewTable(w, "PLAN", "NAME", "CPU", "MEMORY", "EGRESS", "HOURLY", "MONTHLY", "NOTE")
	for i := range res.catalog.App {
		p := &res.catalog.App[i]
		hourly, monthly := res.rate.prices(p.Currency, p.HourlyPriceMicros, p.MonthlyPriceCents)
		table.Row(term.Bold(w, p.Slug), p.Name, cpu(p.VCPU, p.CPULimitMillis), memory(p.MemoryMiB), gib(p.IncludedEgressGiB), hourly, monthly, appNote(p))
	}
	return table.Render()
}

func appNote(p *api.DeploymentPlan) string {
	if p.FreeAllowanceCount <= 0 {
		return ""
	}
	return fmt.Sprintf(freeAppNote, p.FreeAllowanceCount)
}

func dbTable(w io.Writer, res *result) error {
	table := term.NewTable(w, "PLAN", "ENGINE", "CPU", "MEMORY", "STORAGE", "EGRESS", "HOURLY", "MONTHLY")
	for i := range res.catalog.DB {
		p := &res.catalog.DB[i]
		hourly, monthly := res.rate.prices(p.Currency, dbHourlyMicros(p), p.MonthlyPriceCents)
		table.Row(term.Bold(w, p.Slug), orDash(p.Engine), cpu(p.VCPU, p.CPULimitMillis), memory(p.MemoryMiB), gib(p.IncludedDiskGiB), gib(p.IncludedEgressGiB), hourly, monthly)
	}
	return table.Render()
}

func dbHourlyMicros(p *api.DatabasePlan) int64 {
	if p.HourlyPriceMicros != 0 {
		return p.HourlyPriceMicros
	}
	return p.HourlyPriceCents * microsPerCent
}

func (r rate) prices(planCurrency string, hourlyMicros, monthlyCents int64) (hourly, monthly string) {
	if hourlyMicros == 0 && monthlyCents == 0 {
		return freePrice, freePrice
	}
	conv := r
	if !isUSD(planCurrency) {
		conv = rate{currency: currencyCode(planCurrency), perUSD: 1}
	}
	return conv.amount(float64(hourlyMicros) / microsPerUnit), conv.amount(float64(monthlyCents) / centsPerUnit)
}

func (r rate) amount(units float64) string {
	if units == 0 {
		return emptyCell
	}
	return term.Amount(r.currency, units*r.perUSD)
}

func currencyCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func isUSD(code string) bool {
	code = currencyCode(code)
	return code == "" || code == baseCurrency
}

func orDash(s string) string {
	if s == "" {
		return emptyCell
	}
	return s
}

func cpu(vcpu, limitMillis int) string {
	if limitMillis > 0 {
		return strconv.FormatFloat(float64(limitMillis)/millicoresPerCore, 'f', -1, 64)
	}
	return strconv.Itoa(vcpu)
}

func memory(mib int) string {
	if mib <= 0 {
		return emptyCell
	}
	if mib >= mibPerGiB && mib%mibPerGiB == 0 {
		return fmt.Sprintf("%dGiB", mib/mibPerGiB)
	}
	return fmt.Sprintf("%dMiB", mib)
}

func gib(n int) string {
	if n <= 0 {
		return emptyCell
	}
	if n >= gibPerTiB && n%gibPerTiB == 0 {
		return fmt.Sprintf("%dTiB", n/gibPerTiB)
	}
	return fmt.Sprintf("%dGiB", n)
}

func duration(mins int) string {
	switch {
	case mins%minutesPerDay == 0:
		return term.Plural(mins/minutesPerDay, "day", "days")
	case mins%minutesPerHour == 0:
		return term.Plural(mins/minutesPerHour, "hour", "hours")
	}
	return term.Plural(mins, "minute", "minutes")
}

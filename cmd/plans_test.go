package commands

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/pkg/cmdutil"
)

func runPlans(t *testing.T, token string, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (stdout, stderr string, err error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out, errOut bytes.Buffer
	rt.Streams.Out = &out
	rt.Streams.ErrOut = &errOut
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetErr(&errOut)
	if token != "" {
		args = append([]string{"--token", token}, args...)
	}
	root.SetArgs(append([]string{"plans"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func testPlans() []api.Plan {
	return []api.Plan{
		{Slug: "ephemeral-trial", Kind: "ephemeral", VCPU: 1, MemoryMiB: 512, DiskGiB: 5, EgressGiB: 25, Currency: "USD", DefaultRuntimeMin: 4320, Available: true},
		{Slug: "launch", Kind: "persistent", VCPU: 1, MemoryMiB: 512, DiskGiB: 10, EgressGiB: 50, MonthlyPriceCents: 200, HourlyPriceMicros: 2739, Currency: "USD", Available: true},
		{Slug: "micro", Kind: "persistent", VCPU: 1, MemoryMiB: 1024, DiskGiB: 20, EgressGiB: 100, MonthlyPriceCents: 300, HourlyPriceMicros: 4109, Currency: "USD", Available: true},
		{Slug: "retired", Kind: "persistent", VCPU: 8, MemoryMiB: 16384, DiskGiB: 320, MonthlyPriceCents: 5000, Currency: "USD"},
	}
}

func testAppPlans() []api.DeploymentPlan {
	return []api.DeploymentPlan{
		{Name: "Free", Slug: "deploy-free", VCPU: 1, CPULimitMillis: 1000, MemoryMiB: 512, IncludedEgressGiB: 50, Currency: "USD", FreeAllowanceCount: 5, Available: true},
		{Name: "Tiny", Slug: "deploy-tiny", VCPU: 1, CPULimitMillis: 1000, MemoryMiB: 512, IncludedEgressGiB: 50, MonthlyPriceCents: 200, HourlyPriceMicros: 2739, Currency: "USD", Available: true},
		{Name: "Included", Slug: "deploy-backing", VCPU: 1, CPULimitMillis: 250, MemoryMiB: 256, IncludedEgressGiB: 10, Currency: "USD", Available: true},
		{Name: "Gone", Slug: "deploy-gone", VCPU: 4, MemoryMiB: 8192, MonthlyPriceCents: 4000, Currency: "USD"},
	}
}

func usdWallet() api.Wallet {
	return api.Wallet{Currency: "USD", DisplayCurrency: "USD", ExchangeRate: 1}
}

func ngnWallet() api.Wallet {
	return api.Wallet{Currency: "USD", DisplayCurrency: "NGN", ExchangeRate: 1350}
}

func expectAllPlans(wallet api.Wallet, walletErr error) func(*mocks.MockClientAPIMockRecorder) {
	return func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return(testPlans(), nil)
		m.ListDeploymentPlans(gomock.Any()).Return(testAppPlans(), nil)
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		m.GetWallet(gomock.Any()).Return(wallet, walletErr)
	}
}

type planCatalog struct {
	DisplayCurrency string               `json:"display_currency"`
	ExchangeRate    float64              `json:"exchange_rate"`
	VM              []api.Plan           `json:"vm"`
	App             []api.DeploymentPlan `json:"app"`
	DB              []api.DatabasePlan   `json:"db"`
	Errors          map[string]string    `json:"errors"`
	Notes           map[string]string    `json:"notes"`
}

const (
	vmHeading  = "Virtual machines (rumpty vm create --plan)"
	appHeading = "Apps (rumpty deploy --plan)"
	dbHeading  = "Databases (rumpty db create --plan)"
)

func TestPlans_showsEveryKindInSections(t *testing.T) {
	out, stderr, err := runPlans(t, "tok", expectAllPlans(usdWallet(), nil))
	require.NoError(t, err)
	assert.Empty(t, stderr)
	for _, want := range []string{
		vmHeading, "EGRESS", "HOURLY", "MONTHLY", "NOTE",
		"ephemeral-trial", "25GiB", "trial, deleted after 3 days", "micro", "USD 3.00", "USD 0.0041",
		appHeading, "deploy-free", "free, sleeps when idle, 5 per account", "deploy-tiny", "USD 2.00", "USD 0.0027",
		dbHeading, "ENGINE", "STORAGE", "database-seed-lag-1", "postgres", "0.5", "USD 12.50",
	} {
		assert.Contains(t, out, want)
	}
	for _, gone := range []string{"retired", "deploy-gone", "deploy-backing", "database-retired-lag-1", "today's rate"} {
		assert.NotContains(t, out, gone)
	}
	assert.Less(t, bytes.Index([]byte(out), []byte(vmHeading)), bytes.Index([]byte(out), []byte(appHeading)))
	assert.Less(t, bytes.Index([]byte(out), []byte(appHeading)), bytes.Index([]byte(out), []byte(dbHeading)))
}

func TestPlans_typeShowsOneKind(t *testing.T) {
	tests := []struct {
		kind   string
		expect func(*mocks.MockClientAPIMockRecorder)
		want   string
		absent []string
	}{
		{"vm", func(m *mocks.MockClientAPIMockRecorder) { m.ListPlans(gomock.Any()).Return(testPlans(), nil) }, vmHeading, []string{appHeading, dbHeading}},
		{"app", func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDeploymentPlans(gomock.Any()).Return(testAppPlans(), nil)
		}, appHeading, []string{vmHeading, dbHeading}},
		{"DB", func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		}, dbHeading, []string{vmHeading, appHeading}},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			out, _, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
				tt.expect(m)
				m.GetWallet(gomock.Any()).Return(usdWallet(), nil)
			}, "--type", tt.kind)
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			for _, a := range tt.absent {
				assert.NotContains(t, out, a)
			}
		})
	}
}

func TestPlans_rejectsUnknownType(t *testing.T) {
	_, _, err := runPlans(t, "tok", nil, "--type", "gpu")
	require.ErrorContains(t, err, "must be one of all, vm, app, db")
	assert.True(t, config.IsUsageError(err))
}

func TestPlans_convertsToBillingCurrency(t *testing.T) {
	tests := []struct {
		name   string
		wallet api.Wallet
		want   []string
		absent []string
	}{
		{
			name:   "NGN",
			wallet: ngnWallet(),
			want:   []string{"NGN 4,050.00", "NGN 5.55", "NGN 2,700.00", "NGN 3.70", "NGN 16,875.00", "Prices in NGN at today's rate, NGN 1,350.00 to $1."},
			absent: []string{"USD 3.00"},
		},
		{
			name:   "USD",
			wallet: usdWallet(),
			want:   []string{"USD 3.00", "USD 0.0041", "USD 12.50"},
			absent: []string{"NGN", "today's rate"},
		},
		{
			name:   "no rate",
			wallet: api.Wallet{DisplayCurrency: "NGN"},
			want:   []string{"USD 3.00"},
			absent: []string{"NGN"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runPlans(t, "tok", expectAllPlans(tt.wallet, nil))
			require.NoError(t, err)
			for _, w := range tt.want {
				assert.Contains(t, out, w)
			}
			for _, a := range tt.absent {
				assert.NotContains(t, out, a)
			}
		})
	}
}

func TestPlans_keepsNonUSDPlanCurrency(t *testing.T) {
	out, _, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return([]api.Plan{{Slug: "local", VCPU: 1, MonthlyPriceCents: 150000, Currency: "NGN", Available: true}}, nil)
		m.GetWallet(gomock.Any()).Return(ngnWallet(), nil)
	}, "--type", "vm")
	require.NoError(t, err)
	assert.Contains(t, out, "NGN 1,500.00")
	assert.NotContains(t, out, "NGN 2,025,000.00")
}

func TestPlans_fallsBackToUSD(t *testing.T) {
	t.Run("wallet fails", func(t *testing.T) {
		out, stderr, err := runPlans(t, "tok", expectAllPlans(api.Wallet{}, assert.AnError))
		require.NoError(t, err)
		assert.Contains(t, out, "USD 3.00")
		assert.Contains(t, out, appHeading)
		assert.Contains(t, stderr, "Prices in USD: could not load your billing currency")
	})
	t.Run("not logged in", func(t *testing.T) {
		out, stderr, err := runPlans(t, "", func(m *mocks.MockClientAPIMockRecorder) {
			m.ListPlans(gomock.Any()).Return(testPlans(), nil)
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		})
		require.NoError(t, err)
		assert.Contains(t, out, "USD 3.00")
		assert.Contains(t, out, "Run rumpty login to see app plans.")
		assert.Contains(t, out, "database-seed-lag-1")
		assert.Contains(t, stderr, "Prices in USD. Run rumpty login")
	})
	t.Run("not logged in, json", func(t *testing.T) {
		out, _, err := runPlans(t, "", func(m *mocks.MockClientAPIMockRecorder) {
			m.ListPlans(gomock.Any()).Return(testPlans(), nil)
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		}, "--type", "all", "-o", "json")
		require.NoError(t, err)
		var got planCatalog
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		assert.Equal(t, "USD", got.DisplayCurrency)
		assert.Empty(t, got.App)
		assert.Contains(t, got.Notes["app"], "rumpty login")
		assert.Empty(t, got.Errors)
	})
	t.Run("app plans need a login", func(t *testing.T) {
		_, _, err := runPlans(t, "", nil, "--type", "app")
		require.Error(t, err)
		assert.True(t, config.IsUsageError(err))
	})
}

func TestPlans_oneListFailing(t *testing.T) {
	out, stderr, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return(testPlans(), nil)
		m.ListDeploymentPlans(gomock.Any()).Return(nil, assert.AnError)
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		m.GetWallet(gomock.Any()).Return(usdWallet(), nil)
	})
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 1, exit.Code)
	require.ErrorIs(t, exit.Err, assert.AnError)
	assert.Contains(t, exit.Err.Error(), "could not load app plans")
	assert.Contains(t, out, "micro")
	assert.Contains(t, out, "database-seed-lag-1")
	assert.Contains(t, out, "Could not load app plans.")
	assert.Empty(t, stderr)
}

func TestPlans_expiredLoginHidesAppPlans(t *testing.T) {
	for _, status := range []int{401, 403} {
		out, _, err := runPlans(t, "stale", func(m *mocks.MockClientAPIMockRecorder) {
			m.ListPlans(gomock.Any()).Return(testPlans(), nil)
			m.ListDeploymentPlans(gomock.Any()).Return(nil, &api.Error{StatusCode: status, Message: "unauthorized"})
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
			m.GetWallet(gomock.Any()).Return(api.Wallet{}, &api.Error{StatusCode: status, Message: "unauthorized"})
		})
		require.NoError(t, err)
		assert.Contains(t, out, "Run rumpty login to see app plans.")
		assert.Contains(t, out, "USD 3.00")
	}
}

func TestPlans_ignoresRateFromNonUSDWallet(t *testing.T) {
	out, _, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return(testPlans(), nil)
		m.GetWallet(gomock.Any()).Return(api.Wallet{Currency: "EUR", DisplayCurrency: "NGN", ExchangeRate: 1500}, nil)
	}, "--type", "vm")
	require.NoError(t, err)
	assert.Contains(t, out, "USD 3.00")
	assert.NotContains(t, out, "NGN")
}

func TestPlans_everyListFailing(t *testing.T) {
	out, _, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return(nil, assert.AnError)
		m.ListDeploymentPlans(gomock.Any()).Return(nil, assert.AnError)
		m.ListDatabasePlans(gomock.Any()).Return(nil, assert.AnError)
		m.GetWallet(gomock.Any()).Return(usdWallet(), nil)
	})
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

func TestPlans_singleTypeFailing(t *testing.T) {
	_, _, err := runPlans(t, "", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return(nil, assert.AnError)
	}, "--type", "db")
	require.ErrorIs(t, err, assert.AnError)
}

func TestPlans_jsonShapes(t *testing.T) {
	vmOnly := func(m *mocks.MockClientAPIMockRecorder) { m.ListPlans(gomock.Any()).Return(testPlans(), nil) }
	tests := []struct {
		name   string
		args   []string
		expect func(*mocks.MockClientAPIMockRecorder)
		check  func(t *testing.T, out string)
	}{
		{"default is the VM array", []string{"-o", "json"}, vmOnly, func(t *testing.T, out string) {
			var got []api.Plan
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			require.Len(t, got, 3)
			assert.Equal(t, "ephemeral-trial", got[0].Slug)
			assert.Contains(t, out, `"monthly_price_cents": 300`)
		}},
		{"type vm is the VM array", []string{"--type", "vm", "-o", "json"}, vmOnly, func(t *testing.T, out string) {
			var got []api.Plan
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Len(t, got, 3)
		}},
		{"type db is the database array", []string{"--type", "db", "-o", "json"}, func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		}, func(t *testing.T, out string) {
			var got []api.DatabasePlan
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Len(t, got, 3)
		}},
		{"type app is the app array", []string{"--type", "app", "-o", "json"}, func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDeploymentPlans(gomock.Any()).Return(testAppPlans(), nil)
		}, func(t *testing.T, out string) {
			var got []api.DeploymentPlan
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Len(t, got, 2)
		}},
		{"type all is an object", []string{"--type", "all", "-o", "json"}, expectAllPlans(ngnWallet(), nil), func(t *testing.T, out string) {
			var got planCatalog
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Equal(t, "NGN", got.DisplayCurrency)
			assert.InDelta(t, 1350, got.ExchangeRate, 0)
			assert.Len(t, got.VM, 3)
			assert.Len(t, got.App, 2)
			assert.Len(t, got.DB, 3)
			assert.Equal(t, int64(300), got.VM[2].MonthlyPriceCents)
			assert.NotContains(t, out, `"errors"`)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, stderr, err := runPlans(t, "tok", tt.expect, tt.args...)
			require.NoError(t, err)
			assert.Empty(t, stderr)
			tt.check(t, out)
		})
	}
}

func TestPlans_jsonAllReportsFailedList(t *testing.T) {
	out, _, err := runPlans(t, "tok", func(m *mocks.MockClientAPIMockRecorder) {
		m.ListPlans(gomock.Any()).Return(testPlans(), nil)
		m.ListDeploymentPlans(gomock.Any()).Return(testAppPlans(), nil)
		m.ListDatabasePlans(gomock.Any()).Return(nil, assert.AnError)
		m.GetWallet(gomock.Any()).Return(api.Wallet{}, assert.AnError)
	}, "--type", "all", "-o", "json")
	require.ErrorIs(t, err, assert.AnError)
	var got planCatalog
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "USD", got.DisplayCurrency)
	assert.InDelta(t, 1, got.ExchangeRate, 0)
	assert.Len(t, got.VM, 3)
	assert.Empty(t, got.DB)
	assert.Equal(t, assert.AnError.Error(), got.Errors["db"])
}

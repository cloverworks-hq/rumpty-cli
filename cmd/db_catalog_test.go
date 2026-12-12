package commands

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func testDBPlans() []api.DatabasePlan {
	return []api.DatabasePlan{
		{Name: "Playground", Slug: "database-playground-lag-1", Engine: "postgres", ZoneSlug: "lag-1", VCPU: 1, CPULimitMillis: 500, MemoryMiB: 256, IncludedDiskGiB: 1, Currency: "USD", Available: true},
		{Name: "Seed", Slug: "database-seed-lag-1", Engine: "postgres", ZoneSlug: "lag-1", VCPU: 1, MemoryMiB: 512, IncludedDiskGiB: 5, MonthlyPriceCents: 200, Currency: "USD", Available: true},
		{Name: "Cache", Slug: "database-redis-cache-lag-1", Engine: "redis", ZoneSlug: "lag-1", VCPU: 1, MemoryMiB: 1024, IncludedDiskGiB: 2, MonthlyPriceCents: 1250, Currency: "USD", Available: true},
		{Name: "Retired", Slug: "database-retired-lag-1", Engine: "postgres", ZoneSlug: "lag-1", VCPU: 8, MemoryMiB: 16384, IncludedDiskGiB: 320, MonthlyPriceCents: 9000, Currency: "USD"},
	}
}

func testDBVersions() []api.DatabaseVersion {
	return []api.DatabaseVersion{
		{Engine: "mysql", Version: "8.4", Architecture: "amd64", Available: true},
		{Engine: "postgres", Version: "17", Architecture: "amd64", Available: true},
		{Engine: "redis", Version: "8.1", Available: true},
		{Engine: "postgres", Version: "9.6", Architecture: "amd64"},
	}
}

func TestDBPlans_tableNeedsNoLogin(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
	}, "db", "plans")
	require.NoError(t, err)
	for _, want := range []string{
		"PLAN", "NAME", "ENGINE", "ZONE", "VCPU", "MEMORY", "STORAGE", "PRICE",
		"database-playground-lag-1", "Playground", "256MiB", "1GiB", "free",
		"database-seed-lag-1", "512MiB", "5GiB", "USD 2.00/month",
		"database-redis-cache-lag-1", "redis", "USD 12.50/month",
	} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "Retired")
}

func TestDBPlans_showsFractionalCPU(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans()[:1], nil)
	}, "db", "plans")
	require.NoError(t, err)
	assert.Regexp(t, `database-playground-lag-1\s+Playground\s+postgres\s+lag-1\s+0\.5\s+256MiB`, out)
}

func TestDBPlans_filtersByEngine(t *testing.T) {
	for _, engine := range []string{"redis", "REDIS", " redis "} {
		out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
			m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
		}, "db", "plans", "--engine", engine)
		require.NoError(t, err)
		assert.Contains(t, out, "database-redis-cache-lag-1")
		assert.NotContains(t, out, "database-seed-lag-1")
	}
}

func TestDBPlans_postgresqlMeansPostgres(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
	}, "db", "plans", "--engine", "postgresql", "-o", "json")
	require.NoError(t, err)
	var got []api.DatabasePlan
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got, 2)
	assert.Equal(t, "database-playground-lag-1", got[0].Slug)
	assert.Equal(t, "database-seed-lag-1", got[1].Slug)
}

func TestDBPlans_emptyForEngine(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return(testDBPlans(), nil)
	}, "db", "plans", "--engine", "mysql")
	require.NoError(t, err)
	assert.Contains(t, out, "No mysql database plans are available right now.")

	out, err = runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabasePlans(gomock.Any()).Return([]api.DatabasePlan{}, nil)
	}, "db", "plans", "-o", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `[]`, out)
}

func TestDBVersions_table(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabaseVersions(gomock.Any()).Return(testDBVersions(), nil)
	}, "db", "versions")
	require.NoError(t, err)
	for _, want := range []string{"ENGINE", "VERSION", "ARCH", "mysql", "8.4", "amd64", "postgres", "17", "redis", "8.1", "—"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "9.6")
}

func TestDBVersions_filtersByEngineAsJSON(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabaseVersions(gomock.Any()).Return(testDBVersions(), nil)
	}, "db", "versions", "--engine", "postgres", "-o", "json")
	require.NoError(t, err)
	var got []api.DatabaseVersion
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got, 1)
	assert.Equal(t, "17", got[0].Version)
}

func TestDBVersions_empty(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabaseVersions(gomock.Any()).Return([]api.DatabaseVersion{}, nil)
	}, "db", "versions")
	require.NoError(t, err)
	assert.Contains(t, out, "No database versions are available right now.")
}

func TestDBCatalog_rejectsUnknownEngineBeforeCallingAPI(t *testing.T) {
	for _, sub := range []string{"plans", "versions"} {
		_, err := runCatalog(t, nil, "db", sub, "--engine", "MongoDB")
		require.ErrorContains(t, err, `invalid --engine "MongoDB": must be one of postgres, mysql, redis`)
		assert.True(t, config.IsUsageError(err))
	}
}

func TestDBCatalog_rejectsInvalidOutput(t *testing.T) {
	_, err := runCatalog(t, nil, "db", "versions", "-o", "yaml")
	require.ErrorContains(t, err, "unknown output format")
	assert.True(t, config.IsUsageError(err))
}

func TestDBCatalog_reportsAPIError(t *testing.T) {
	out, err := runCatalog(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListDatabaseVersions(gomock.Any()).Return(nil, assert.AnError)
	}, "db", "versions")
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

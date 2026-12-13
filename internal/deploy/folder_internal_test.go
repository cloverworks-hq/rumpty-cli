package deploy

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func TestLink_roundTrip(t *testing.T) {
	dir := t.TempDir()
	link, err := readLink(dir)
	require.NoError(t, err)
	assert.Nil(t, link)

	require.NoError(t, writeLink(dir, projectLink{Workspace: "ws-uid", Deployment: "dep-uid"}))
	data, err := os.ReadFile(filepath.Join(dir, ".rumpty", "project.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":1,"workspace":"ws-uid","deployment":"dep-uid"}`, string(data))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, ".rumpty", "project.json"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
		entries, err := os.ReadDir(filepath.Join(dir, ".rumpty"))
		require.NoError(t, err)
		assert.Len(t, entries, 1, "no temp files left behind")
	}

	link, err = readLink(dir)
	require.NoError(t, err)
	assert.Equal(t, &projectLink{Version: 1, Workspace: "ws-uid", Deployment: "dep-uid"}, link)
}

func TestLink_invalid(t *testing.T) {
	for _, body := range []string{"not json", `{"version":2,"workspace":"w","deployment":"d"}`, `{"version":1,"workspace":"w"}`} {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".rumpty"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".rumpty", "project.json"), []byte(body), 0o600))
		_, err := readLink(dir)
		require.ErrorContains(t, err, "is not a valid link file; delete it", body)
	}
}

var (
	testWorkspaces = []api.Workspace{{UID: "ws-1", Slug: "acme"}, {UID: "ws-2", Slug: "side", IsDefault: true}}
	testPlans      = []api.DeploymentPlan{
		{Slug: "deploy-scale", Name: "Scale", VCPU: 2, MemoryMiB: 4096, MonthlyPriceCents: 4000, Currency: "USD", Available: true},
		{Slug: "deploy-tiny", Name: "Tiny", CPULimitMillis: 500, MemoryMiB: 1024, MonthlyPriceCents: 500, Currency: "USD", Available: true},
		{Slug: "deploy-free", Name: "Free", CPULimitMillis: 250, MemoryMiB: 512, FreeAllowanceCount: 1, Currency: "USD", Available: true},
		{Slug: "deploy-gone", Name: "Gone", MonthlyPriceCents: 1, Available: false},
	}
)

func runSetup(t *testing.T, input string, interactive bool, flags *setupFlags, plans []api.DeploymentPlan) (setupAnswers, string, error) {
	t.Helper()
	var out bytes.Buffer
	answers, err := askSetup(newPrompter(strings.NewReader(input), &out), interactive, flags, &setupDefaults{name: "my-app", workspace: "acme", port: 3000}, testWorkspaces, plans)
	return answers, out.String(), err
}

func TestAskSetup_enterKeepsEveryDefault(t *testing.T) {
	answers, out, err := runSetup(t, "\n\n\n\n\n", true, &setupFlags{}, testPlans)
	require.NoError(t, err)
	assert.Equal(t, setupAnswers{name: "my-app", workspace: testWorkspaces[0], plan: testPlans[2], port: 3000}, answers)
	assert.Contains(t, out, "Name (my-app): ")
	assert.Contains(t, out, "Workspace (acme): ")
	assert.Contains(t, out, "Plan (deploy-free): ")
	assert.Contains(t, out, "Port (3000): ")
	assert.Contains(t, out, "Create my-app in acme on Free (free), port 3000? [Y/n]")
	assert.Regexp(t, `deploy-free\s+Free\s+0.25 vCPU\s+512 MiB\s+free`, out)
	assert.Regexp(t, `deploy-tiny\s+Tiny\s+0.5 vCPU\s+1 GiB\s+USD 5.00/month`, out)
	assert.NotContains(t, out, "deploy-gone")
	assert.Less(t, strings.Index(out, "deploy-free"), strings.Index(out, "deploy-tiny"), "cheapest first")
}

func TestAskSetup_answersAndRetries(t *testing.T) {
	answers, out, err := runSetup(t, "My Cool App!\nnope\nside\nscale\n99999\n8000\ny\n", true, &setupFlags{}, testPlans)
	require.NoError(t, err)
	assert.Equal(t, setupAnswers{name: "my-cool-app", workspace: testWorkspaces[1], plan: testPlans[0], port: 8000}, answers)
	assert.Contains(t, out, `workspace "nope" not found; your workspaces: acme, side`)
	assert.Contains(t, out, "enter a port between 1 and 65535")
}

func TestAskSetup_flagsSkipTheirQuestions(t *testing.T) {
	answers, out, err := runSetup(t, "\n", true, &setupFlags{name: "api", workspace: "side", plan: "Tiny", port: 9000}, testPlans)
	require.NoError(t, err)
	assert.Equal(t, setupAnswers{name: "api", workspace: testWorkspaces[1], plan: testPlans[1], port: 9000}, answers)
	assert.NotContains(t, out, "Name (")
	assert.NotContains(t, out, "Workspace (")
	assert.NotContains(t, out, "Plan (")
	assert.NotContains(t, out, "Port (")
	assert.Contains(t, out, "Create api in side on Tiny (USD 5.00/month), port 9000? [Y/n]")
}

func TestAskSetup_yesAcceptsDefaultsWithoutAsking(t *testing.T) {
	answers, out, err := runSetup(t, "", true, &setupFlags{yes: true}, testPlans)
	require.NoError(t, err)
	assert.Equal(t, setupAnswers{name: "my-app", workspace: testWorkspaces[0], plan: testPlans[2], port: 3000}, answers)
	assert.Empty(t, out)
}

func TestAskSetup_cheapestWhenThereIsNoFreePlan(t *testing.T) {
	answers, _, err := runSetup(t, "", true, &setupFlags{yes: true}, testPlans[:2])
	require.NoError(t, err)
	assert.Equal(t, "deploy-tiny", answers.plan.Slug)
}

func TestAskSetup_noTerminalNeedsAPlan(t *testing.T) {
	for _, flags := range []*setupFlags{{}, {yes: true}} {
		_, out, err := runSetup(t, "", false, flags, testPlans)
		require.ErrorContains(t, err, "choose a plan with --plan")
		assert.True(t, config.IsUsageError(err))
		assert.Contains(t, err.Error(), "deploy-free")
		assert.Empty(t, out)
	}

	answers, out, err := runSetup(t, "", false, &setupFlags{plan: "deploy-tiny"}, testPlans)
	require.NoError(t, err)
	assert.Equal(t, setupAnswers{name: "my-app", workspace: testWorkspaces[0], plan: testPlans[1], port: 3000}, answers)
	assert.Empty(t, out)
}

func TestAskSetup_badFlags(t *testing.T) {
	_, _, err := runSetup(t, "", true, &setupFlags{plan: "huge"}, testPlans)
	require.ErrorContains(t, err, `unknown plan "huge"`)
	_, _, err = runSetup(t, "", true, &setupFlags{workspace: "nope"}, testPlans)
	require.ErrorContains(t, err, `workspace "nope" not found`)
	_, _, err = runSetup(t, "", true, &setupFlags{name: "!!!"}, testPlans)
	require.ErrorContains(t, err, "--name needs at least one letter or digit")
}

func TestAskSetup_declineOrEOFCreatesNothing(t *testing.T) {
	_, _, err := runSetup(t, "\n\n\n\nn\n", true, &setupFlags{}, testPlans)
	require.ErrorIs(t, err, errSetupCancelled)
	_, _, err = runSetup(t, "app\n", true, &setupFlags{}, testPlans)
	require.ErrorIs(t, err, errSetupCancelled)
}

func TestCheckFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	require.NoError(t, CheckFolder(dir))
	require.ErrorIs(t, CheckFolder(file), ErrNotAFolder)
	err := CheckFolder(filepath.Join(dir, "missing"))
	require.ErrorIs(t, err, ErrNotAFolder)
	assert.Contains(t, err.Error(), `missing" is not a folder`)

	if runtime.GOOS == "windows" {
		return
	}
	locked := filepath.Join(dir, "locked")
	require.NoError(t, os.Mkdir(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // G302: restore access so the temp dir can be removed
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("running with permission to read any folder")
	}
	err = CheckFolder(filepath.Join(locked, "app"))
	require.ErrorIs(t, err, os.ErrPermission)
	assert.NotErrorIs(t, err, ErrNotAFolder)
}

func TestIsHomeOrRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	assert.True(t, isHomeOrRoot(home))
	assert.True(t, isHomeOrRoot(filepath.VolumeName(home)+string(filepath.Separator)))
	assert.False(t, isHomeOrRoot(filepath.Join(home, "app")))
}

func TestFolderOptions_validatePort(t *testing.T) {
	for _, port := range []int{0, 1, 8080, 65535} {
		require.NoError(t, (&FolderOptions{Port: port}).validate(), port)
	}
	for _, port := range []int{-1, 65536} {
		err := (&FolderOptions{Port: port}).validate()
		require.ErrorContains(t, err, "--port must be between 1 and 65535", port)
		assert.True(t, config.IsUsageError(err))
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"My App": "my-app", "  --Hello__World--  ": "hello-world", "café": "caf", "!!!": "", strings.Repeat("a", 70): strings.Repeat("a", 63)} {
		assert.Equal(t, want, slugify(in), in)
	}
}

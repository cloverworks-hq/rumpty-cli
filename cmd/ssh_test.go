package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func TestSSH_wrongNumberOfArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no arguments", []string{"ssh"}, "accepts 1 arg(s), received 0"},
		{"two arguments", []string{"ssh", "my-vm", "uptime"}, "accepts 1 arg(s), received 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestSSH_requiresLoginAndWorkspace(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"nothing set", []string{"ssh", "my-vm"}, "missing rumpty login or $RUMPTY_API_KEY, $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"token but no workspace", []string{"ssh", "--token", "tok", "my-vm"}, "missing $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"workspace but no token", []string{"ssh", "--ws", "acme", "my-vm"}, "missing rumpty login or $RUMPTY_API_KEY"},
		{"workspace alias but no token", []string{"ssh", "--workspace", "acme", "my-vm"}, "missing rumpty login or $RUMPTY_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestSSH_flags(t *testing.T) {
	_, err := runCLI(t, "ssh", "--bogus", "my-vm")
	require.ErrorContains(t, err, "unknown flag: --bogus")

	_, err = runCLI(t, "ssh", "my-vm", "--user")
	require.ErrorContains(t, err, "flag needs an argument: --user")

	cmd := findCommand(t, "ssh")
	for _, f := range []struct{ name, short string }{
		{"identity", "i"},
		{"user", ""},
		{"ssh-debug", ""},
	} {
		flag := cmd.Flags().Lookup(f.name)
		require.NotNil(t, flag, f.name)
		assert.Equal(t, f.short, flag.Shorthand, f.name)
	}
}

func TestSSH_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "ssh") {
		t.Run(ex.line, func(t *testing.T) {
			if ex.target.Name() == "ssh" {
				assert.Equal(t, []string{"my-vm"}, ex.args)
			}
		})
	}
}

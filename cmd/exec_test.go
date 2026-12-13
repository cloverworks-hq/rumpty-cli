package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	rumptyssh "github.com/cloverworks-hq/rumpty-cli/internal/ssh"
)

func TestExec_requiresLoginAndWorkspace(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"nothing set", []string{"exec", "my-vm", "--", "uptime"}, "missing rumpty login or $RUMPTY_API_KEY, $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"token but no workspace", []string{"exec", "--token", "tok", "my-vm", "--", "uptime"}, "missing $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"workspace but no token", []string{"exec", "--ws", "acme", "my-vm", "--", "uptime"}, "missing rumpty login or $RUMPTY_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestExec_needsAVMAndACommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no arguments", []string{"exec"}, "vm name or slug is required"},
		{"VM only", []string{"exec", "my-vm"}, "remote command is required (e.g. rumpty exec my-vm -- uptime)"},
		{"separator but no command", []string{"exec", "my-vm", "--"}, "remote command is required (e.g. rumpty exec my-vm -- uptime)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{tt.args[0], "--token", "tok", "--ws", "acme"}, tt.args[1:]...)
			_, err := runCLI(t, args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestExec_flags(t *testing.T) {
	_, err := runCLI(t, "exec", "--bogus", "my-vm", "--", "uptime")
	require.ErrorContains(t, err, "unknown flag: --bogus")

	// Flags after "--" belong to the remote command, not to rumpty.
	cmd := findCommand(t, "exec")
	require.NoError(t, cmd.ParseFlags([]string{"my-vm", "-t", "--", "ls", "--bogus", "-i"}))
	tty, err := cmd.Flags().GetBool("tty")
	require.NoError(t, err)
	assert.True(t, tty)
	identity, err := cmd.Flags().GetString("identity")
	require.NoError(t, err)
	assert.Empty(t, identity)
	assert.Equal(t, []string{"my-vm", "ls", "--bogus", "-i"}, cmd.Flags().Args())
	assert.Equal(t, 1, cmd.Flags().ArgsLenAtDash())

	for _, f := range []struct{ name, short string }{
		{"tty", "t"},
		{"identity", "i"},
		{"user", ""},
		{"ssh-debug", ""},
	} {
		flag := cmd.Flags().Lookup(f.name)
		require.NotNil(t, flag, f.name)
		assert.Equal(t, f.short, flag.Shorthand, f.name)
	}
}

func TestExec_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "exec") {
		t.Run(ex.line, func(t *testing.T) {
			vm, command, err := rumptyssh.ParseExecArgs(ex.args)
			require.NoError(t, err)
			assert.Equal(t, "my-vm", vm)
			assert.NotEmpty(t, command)
		})
	}
}

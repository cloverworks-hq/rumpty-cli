package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	rumptyssh "github.com/cloverworks-hq/rumpty-cli/internal/ssh"
)

func TestCopy_wrongNumberOfArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no arguments", []string{"copy"}, "accepts 2 arg(s), received 0"},
		{"one argument", []string{"copy", "./app.tar.gz"}, "accepts 2 arg(s), received 1"},
		{"three arguments", []string{"copy", "a", "b", "my-vm:/tmp/"}, "accepts 2 arg(s), received 3"},
		{"cp alias", []string{"cp", "./app.tar.gz"}, "accepts 2 arg(s), received 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestCopy_requiresLoginAndWorkspace(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"nothing set", []string{"copy", "./a", "my-vm:/tmp/"}, "missing rumpty login or $RUMPTY_API_KEY, $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"token but no workspace", []string{"copy", "--token", "tok", "./a", "my-vm:/tmp/"}, "missing $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"workspace but no token", []string{"copy", "--ws", "acme", "./a", "my-vm:/tmp/"}, "missing rumpty login or $RUMPTY_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestCopy_needsExactlyOneRemotePath(t *testing.T) {
	tests := []struct {
		name string
		src  string
		dest string
		want string
	}{
		{"both local", "./a", "./b", "one of src or dest must be a remote path"},
		{"both remote", "vm-a:/etc/hosts", "vm-b:/tmp/", "only one of src or dest may be a remote path"},
		{"colon with no VM name counts as local", "./a", ":/tmp/", "one of src or dest must be a remote path"},
		{"blank VM name in dest", "./a", " :tmp", "remote dest is missing a VM name"},
		{"blank VM name in src", " :hosts", "./a", "remote src is missing a VM name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, "copy", "--token", "tok", "--ws", "acme", tt.src, tt.dest)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestCopy_flags(t *testing.T) {
	_, err := runCLI(t, "copy", "--bogus", "./a", "my-vm:/tmp/")
	require.ErrorContains(t, err, "unknown flag: --bogus")

	_, err = runCLI(t, "copy", "-i")
	require.ErrorContains(t, err, "flag needs an argument: 'i' in -i")

	cmd := findCommand(t, "copy")
	for _, f := range []struct{ name, short string }{
		{"recursive", "r"},
		{"identity", "i"},
		{"user", ""},
		{"ssh-debug", ""},
	} {
		flag := cmd.Flags().Lookup(f.name)
		require.NotNil(t, flag, f.name)
		assert.Equal(t, f.short, flag.Shorthand, f.name)
	}
}

func TestCopy_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "copy") {
		t.Run(ex.line, func(t *testing.T) {
			require.Len(t, ex.args, 2)
			_, err := rumptyssh.ParseCopyPaths(ex.args[0], ex.args[1])
			require.NoError(t, err)
		})
	}
}

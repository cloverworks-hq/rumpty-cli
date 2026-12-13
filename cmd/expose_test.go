package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

// With a token and workspace given, the checks in the command itself are all
// that is left; none of them reaches the API.
var signedIn = []string{"--token", "tok", "--ws", "acme"}

func runSignedIn(t *testing.T, args ...string) error {
	t.Helper()
	full := append([]string{args[0]}, signedIn...)
	_, err := runCLI(t, append(full, args[1:]...)...)
	return err
}

func TestExpose_arguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no VM name", []string{"expose", "--port", "8080"}, "missing VM name"},
		{"two VM names", []string{"expose", "web", "api", "--port", "8080"}, `unexpected argument "api"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runSignedIn(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}

	err := runSignedIn(t, "expose", "web", "api", "--port", "8080")
	assert.ErrorContains(t, err, "rumpty vm expose ls web --ws <workspace>")
}

func TestExpose_requiresLoginAndWorkspace(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"nothing set", []string{"expose", "web", "-p", "8080"}, "missing rumpty login or $RUMPTY_API_KEY, $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"token but no workspace", []string{"expose", "--token", "tok", "web", "-p", "8080"}, "missing $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>"},
		{"workspace but no token", []string{"expose", "--workspace", "acme", "web", "-p", "8080"}, "missing rumpty login or $RUMPTY_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runCLI(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestExpose_portAndProtocol(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"port missing", []string{"expose", "web"}, "--port is required"},
		{"port zero", []string{"expose", "web", "--port", "0"}, "--port is required"},
		{"port negative", []string{"expose", "web", "--port", "-1"}, "--port must be between 1 and 65535"},
		{"port too large", []string{"expose", "web", "--port", "65536"}, "--port must be between 1 and 65535"},
		{"port not a number", []string{"expose", "web", "--port", "http"}, `invalid argument "http" for "-p, --port" flag`},
		{"unknown protocol", []string{"expose", "web", "-p", "8080", "--protocol", "tcp"}, "--protocol must be http or grpc"},
		{"bad port wins over bad protocol", []string{"expose", "web", "-p", "70000", "--protocol", "tcp"}, "--port must be between 1 and 65535"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runSignedIn(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestExpose_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "expose") {
		t.Run(ex.line, func(t *testing.T) {
			require.Len(t, ex.args, 1)
			port, err := ex.target.Flags().GetInt("port")
			require.NoError(t, err)
			assert.Positive(t, port)
		})
	}
}

func TestUnexpose_arguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no VM name", []string{"unexpose", "--name", "app"}, "missing VM name"},
		{"two VM names", []string{"unexpose", "web", "api", "--name", "app"}, `unexpected argument "api"`},
		{"name missing", []string{"unexpose", "web"}, "--name is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runSignedIn(t, tt.args...)
			require.ErrorContains(t, err, tt.want)
			assert.True(t, config.IsUsageError(err), err)
		})
	}
}

func TestUnexpose_requiresLoginAndWorkspace(t *testing.T) {
	_, err := runCLI(t, "unexpose", "web", "--name", "app")
	require.ErrorContains(t, err, "missing rumpty login or $RUMPTY_API_KEY, $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>")
	assert.True(t, config.IsUsageError(err), err)

	_, err = runCLI(t, "unexpose", "--token", "tok", "web", "--name", "app")
	require.ErrorContains(t, err, "missing $RUMPTY_WORKSPACE, --ws, or rumpty workspaces use <slug>")
}

func TestUnexpose_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "unexpose") {
		t.Run(ex.line, func(t *testing.T) {
			require.Len(t, ex.args, 1)
			name, err := ex.target.Flags().GetString("name")
			require.NoError(t, err)
			assert.NotEmpty(t, name)
		})
	}
}

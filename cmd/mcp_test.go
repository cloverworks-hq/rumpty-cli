package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runMCP(t *testing.T, args ...string) (string, error) {
	t.Helper()
	rt, _ := newRuntime(t, &config.Config{})
	var out bytes.Buffer
	rt.Streams.Out = &out
	cmd := newMCPCmd(rt)
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	err := cmd.Execute()
	return out.String(), err
}

func TestMCPClientSnippetsAreValid(t *testing.T) {
	for _, c := range mcpClients {
		t.Run(c.ID, func(t *testing.T) {
			assert.Contains(t, c.Setup, mcpURL)
			assert.Contains(t, c.SignIn, mcpURL)
			assert.NotEmpty(t, c.Check)
			assert.NotEmpty(t, c.SignInCheck)
			assert.NotContains(t, c.SignIn, "Authorization", "a header turns browser sign-in off")
			assert.NotContains(t, c.SignIn, config.EnvToken)
			assertJSONBlocksValid(t, c.ID, c.Setup)
			assertJSONBlocksValid(t, c.ID, c.SignIn)
		})
	}
}

func assertJSONBlocksValid(t *testing.T, id, steps string) {
	t.Helper()
	lines := strings.Split(steps, "\n")
	for i, line := range lines {
		if line != "{" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if lines[j] == "}" {
				block := strings.Join(lines[i:j+1], "\n")
				assert.True(t, json.Valid([]byte(block)), "invalid JSON in %s setup:\n%s", id, block)
				break
			}
		}
	}
}

func TestMCPNeverPrintsTheKey(t *testing.T) {
	isolateCreds(t)
	t.Setenv(config.EnvToken, "rumpty_secret_value")
	for _, args := range [][]string{nil, {"--api-key"}, {"cursor"}, {"claude-code", "--api-key"}, {"-o", "json"}, {"zed", "-o", "json"}} {
		out, err := runMCP(t, args...)
		require.NoError(t, err)
		assert.NotContains(t, out, "rumpty_secret_value", "args %v", args)
	}
}

func TestMCPOverviewAndJSON(t *testing.T) {
	isolateCreds(t)
	out, err := runMCP(t)
	require.NoError(t, err)
	assert.Contains(t, out, mcpURL)
	assert.Contains(t, out, "Browser sign-in")
	assert.Contains(t, out, "--api-key")
	assert.NotContains(t, out, "export "+config.EnvToken)
	for _, c := range mcpClients {
		assert.Contains(t, out, "rumpty mcp "+c.ID)
	}

	out, err = runMCP(t, "--api-key")
	require.NoError(t, err)
	assert.Contains(t, out, mcpKeysURL, "points to where keys are made when none is set")

	out, err = runMCP(t, "Cursor", "-o", "json")
	require.NoError(t, err)
	var info mcpInfo
	require.NoError(t, json.Unmarshal([]byte(out), &info))
	assert.Equal(t, mcpURL, info.URL)
	assert.False(t, info.KeySet)
	assert.Equal(t, []string{"oauth", "api_key"}, info.AuthMethods)
	require.Len(t, info.Clients, 1)
	assert.Equal(t, "cursor", info.Clients[0].ID)
	assert.NotEmpty(t, info.Clients[0].SignIn)
	assert.NotEmpty(t, info.Clients[0].Setup)
}

func TestMCPRejectsUnknownClient(t *testing.T) {
	isolateCreds(t)
	_, err := runMCP(t, "notepad")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "claude-code")
}

func TestMCPKeyStepMatchesHowTheClientGetsTheKey(t *testing.T) {
	isolateCreds(t)
	for _, c := range mcpClients {
		out, err := runMCP(t, c.ID)
		require.NoError(t, err)
		assert.NotContains(t, out, "export "+config.EnvToken, "%s sign-in needs no key", c.ID)
		assert.Contains(t, out, "rumpty mcp "+c.ID+" --api-key")

		out, err = runMCP(t, c.ID, "--api-key")
		require.NoError(t, err)
		assert.Equal(t, c.UsesEnv, strings.Contains(out, "export "+config.EnvToken), "%s", c.ID)
		assert.Equal(t, c.UsesEnv, strings.Contains(c.Setup, config.EnvToken), "%s setup and UsesEnv disagree", c.ID)
	}
}

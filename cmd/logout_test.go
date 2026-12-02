package commands

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func TestLogout_rejectsArguments(t *testing.T) {
	_, err := runCLI(t, "logout", "extra")
	require.ErrorContains(t, err, `unknown command "extra" for "rumpty logout"`)

	_, err = runCLI(t, "logout", "--all", "extra")
	require.ErrorContains(t, err, `unknown command "extra" for "rumpty logout"`)
}

func TestLogout_rejectsUnknownFlag(t *testing.T) {
	_, err := runCLI(t, "logout", "--everyone")
	require.ErrorContains(t, err, "unknown flag: --everyone")

	_, err = runCLI(t, "logout", "--all=maybe")
	require.ErrorContains(t, err, "invalid argument")
}

func TestLogout_allNeedsALogin(t *testing.T) {
	out, err := runCLI(t, "logout", "--all")
	require.ErrorContains(t, err, "not logged in: run rumpty login, then rumpty logout --all")
	assert.NotContains(t, out, "Signed out")
}

func TestLogout_allNeedsABrowserLoginNotAnAPIKey(t *testing.T) {
	_, err := runCLI(t, "logout", "--all", "--token", "rumpty_abc")
	require.ErrorContains(t, err, "needs a browser login, not an API key")
}

func TestLogout_withoutALoginSaysLoggedOut(t *testing.T) {
	out, err := runCLI(t, "logout")
	require.NoError(t, err)
	assert.Contains(t, out, "Logged out.")
}

func TestLogout_endsTheSessionAndRemovesTheSavedLogin(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		expect func(m *mocks.MockClientAPIMockRecorder)
		want   string
	}{
		{"logout", []string{"logout"}, func(m *mocks.MockClientAPIMockRecorder) { m.Logout(gomock.Any()) }, "Logged out."},
		{"logout --all", []string{"logout", "--all"}, func(m *mocks.MockClientAPIMockRecorder) { m.LogoutAll(gomock.Any()) }, "Signed out of all sessions."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateCreds(t)
			t.Setenv(credentials.EnvNoKeychain, "1")
			require.NoError(t, credentials.Save(credentials.File{Token: "session-token", APIURL: "https://api.example"}))

			rt, mock := newRuntime(t, &config.Config{})
			tt.expect(mock.EXPECT())
			var out bytes.Buffer
			rt.Streams.ErrOut = &out

			root := NewRoot(rt)
			root.SetArgs(tt.args)
			root.SetOut(&out)
			root.SetErr(&out)
			require.NoError(t, root.ExecuteContext(context.Background()))

			assert.Contains(t, out.String(), tt.want)
			creds, err := credentials.Load()
			require.NoError(t, err)
			assert.Empty(t, creds.Token)
		})
	}
}

func TestLogout_helpExamplesParse(t *testing.T) {
	for _, ex := range parseHelpExamples(t, "logout") {
		t.Run(ex.line, func(t *testing.T) {
			assert.Equal(t, "logout", ex.target.Name())
			assert.Empty(t, ex.args)
		})
	}
}

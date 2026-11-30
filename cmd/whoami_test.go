package commands

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runWhoami(t *testing.T, setup func(m *mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	root := NewRoot(rt)
	root.SetArgs(append([]string{"whoami"}, args...))
	root.SetOut(out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

func TestWhoami_notLoggedIn(t *testing.T) {
	out, err := runWhoami(t, nil)
	require.Error(t, err)
	assert.True(t, config.IsUsageError(err), err)
	assert.Contains(t, err.Error(), "missing rumpty login")
	assert.Empty(t, out)
}

func TestWhoami_printsAccount(t *testing.T) {
	out, err := runWhoami(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.Me(gomock.Any()).Return(api.User{Username: "cokerrd"}, nil)
	}, "--token", "tok", "--ws", "dev-123")
	require.NoError(t, err)
	assert.Contains(t, out, "Username:")
	assert.Contains(t, out, "cokerrd")
	assert.Contains(t, out, "Workspace:")
	assert.Contains(t, out, "dev-123")
}

func TestWhoami_invalidToken(t *testing.T) {
	out, err := runWhoami(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.Me(gomock.Any()).Return(api.User{}, assert.AnError)
	}, "--token", "tok")
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

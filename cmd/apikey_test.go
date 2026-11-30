package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runAPIKey(t *testing.T, setup func(m *mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	root := NewRoot(rt)
	root.SetArgs(append([]string{"api-key"}, args...))
	root.SetOut(out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

var testAPIKey = api.APIKey{
	UID:        "7c1e2f9a-4b3d-4e8f-9a1b-2c3d4e5f6a7b",
	Name:       "bot",
	Prefix:     "3f9a1c2e",
	Scopes:     []string{"cli"},
	ExpiresAt:  "2027-02-16T10:24:00Z",
	CreatedAt:  "2026-11-18T10:24:00Z",
	LastUsedAt: "2026-11-18T11:02:13Z",
}

func TestAPIKeyList_printsKeys(t *testing.T) {
	out, err := runAPIKey(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAPIKeys(gomock.Any()).Return([]api.APIKey{testAPIKey}, nil)
	}, "ls", "--token", "tok")
	require.NoError(t, err)
	for _, want := range []string{"NAME", "PREFIX", "bot", "3f9a1c2e", "2027-02-16"} {
		assert.Contains(t, out, want)
	}
}

func TestAPIKeyList_json(t *testing.T) {
	out, err := runAPIKey(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAPIKeys(gomock.Any()).Return([]api.APIKey{testAPIKey}, nil)
	}, "ls", "--token", "tok", "-o", "json")
	require.NoError(t, err)
	assert.True(t, json.Valid([]byte(out)), out)
	assert.Contains(t, out, `"prefix": "3f9a1c2e"`)
}

func TestAPIKeyList_notLoggedIn(t *testing.T) {
	out, err := runAPIKey(t, nil, "ls")
	require.Error(t, err)
	assert.True(t, config.IsUsageError(err), err)
	assert.Empty(t, out)
}

func TestAPIKeyLs_apiError(t *testing.T) {
	out, err := runAPIKey(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListAPIKeys(gomock.Any()).Return(nil, assert.AnError)
	}, "ls", "--token", "tok")
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

package commands

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runSSHKeyList(t *testing.T, setup func(*mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	var out bytes.Buffer
	rt.Streams.Out = &out
	root := NewRoot(rt)
	root.SetOut(&out)
	root.SetArgs(append([]string{"--token", "tok", "ssh-key", "ls"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestSSHKeyList_output(t *testing.T) {
	keys := []api.SSHKey{{UID: "key-1", Name: "Dev Laptop", Type: "ssh-ed25519", Fingerprint: "SHA256:abc"}}
	untyped := []api.SSHKey{{UID: "key-2", Name: "Old Key", Fingerprint: "SHA256:def"}}
	for _, tc := range []struct {
		name     string
		args     []string
		keys     []api.SSHKey
		want     []string
		wantJSON string
	}{
		{name: "table", keys: keys, want: []string{"NAME", "UID", "FINGERPRINT", "TYPE", "Dev Laptop", "key-1", "Dev Laptop   key-1   SHA256:abc    ssh-ed25519\n"}},
		{name: "json", args: []string{"-o", "json"}, keys: keys, wantJSON: `[{"uid":"key-1","name":"Dev Laptop","type":"ssh-ed25519","fingerprint":"SHA256:abc"}]`},
		{name: "json without type", args: []string{"-o", "json"}, keys: untyped, wantJSON: `[{"uid":"key-2","name":"Old Key","fingerprint":"SHA256:def"}]`},
		{name: "table without type", keys: untyped, want: []string{"NAME      UID     FINGERPRINT   TYPE\n", "Old Key   key-2   SHA256:def    —\n"}},
		{name: "empty table", keys: []api.SSHKey{}, want: []string{"No SSH keys on your account yet. Run rumpty ssh-key add to add one."}},
		{name: "empty json", args: []string{"-o", "json"}, keys: []api.SSHKey{}, wantJSON: `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runSSHKeyList(t, func(m *mocks.MockClientAPIMockRecorder) {
				m.ListSSHKeys(gomock.Any(), "acme").Return(tc.keys, nil)
			}, append([]string{"--ws", "acme"}, tc.args...)...)
			require.NoError(t, err)
			if tc.wantJSON != "" {
				assert.JSONEq(t, tc.wantJSON, out)
			}
			for _, want := range tc.want {
				assert.Contains(t, out, want)
			}
		})
	}
}

func TestSSHKeyList_rejectsInvalidOutput(t *testing.T) {
	_, err := runSSHKeyList(t, nil, "--ws", "acme", "-o", "yaml")
	require.ErrorContains(t, err, "unknown output format")
	assert.True(t, config.IsUsageError(err))
}

func TestSSHKeyList_requiresWorkspace(t *testing.T) {
	out, err := runSSHKeyList(t, nil)
	require.ErrorContains(t, err, "--ws")
	assert.True(t, config.IsUsageError(err))
	assert.Empty(t, out)
}

func TestSSHKeyList_reportsAPIError(t *testing.T) {
	out, err := runSSHKeyList(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.ListSSHKeys(gomock.Any(), "acme").Return(nil, assert.AnError)
	}, "--ws", "acme")
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, out)
}

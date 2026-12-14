package ssh_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	rumptyssh "github.com/cloverworks-hq/rumpty-cli/internal/ssh"
)

func testCAKey(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)
	return signer, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
}

func hostCASession(port int, keys ...string) *api.CertResponse {
	return &api.CertResponse{
		VMSlug:           "my-vm",
		Username:         "ubuntu",
		RouterUser:       "ubuntu+my-vm",
		EdgeHost:         "ssh.example.com",
		EdgePort:         port,
		Certificate:      "ssh-ed25519-cert-v01@openssh.com AAAA",
		HostCAPublicKeys: keys,
	}
}

func TestWriteSessionKeys_hostCAKnownHosts(t *testing.T) {
	t.Parallel()
	key, err := rumptyssh.NewKeyPair()
	require.NoError(t, err)
	_, first := testCAKey(t)
	_, second := testCAKey(t)

	tests := []struct {
		name    string
		session *api.CertResponse
		want    string
	}{
		{"default port", hostCASession(22, first+" host-ca-2026", second), "@cert-authority ssh.example.com " + first + "\n@cert-authority ssh.example.com " + second + "\n"},
		{"custom port", hostCASession(2222, first), "@cert-authority [ssh.example.com]:2222 " + first + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			keyPath, _, knownHosts, cleanup, err := rumptyssh.WriteSessionKeysForTest(key, tt.session)
			require.NoError(t, err)
			defer cleanup()

			require.NotEmpty(t, knownHosts)
			data, err := os.ReadFile(knownHosts)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(data))
			if runtime.GOOS != "windows" {
				info, err := os.Stat(knownHosts)
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			}

			proxy := rumptyssh.BuildProxyCommandWithKnownHostsForTest("/usr/bin/ssh", tt.session, keyPath, keyPath+"-cert.pub", knownHosts)
			assert.Contains(t, proxy, "'StrictHostKeyChecking=yes'")
			assert.Contains(t, proxy, "'UserKnownHostsFile="+knownHosts+"'")
			assert.Contains(t, proxy, "'GlobalKnownHostsFile="+knownHosts+"'")
			assert.Contains(t, proxy, "'UpdateHostKeys=no'")
			assert.Contains(t, proxy, "'VerifyHostKeyDNS=no'")
			assert.Contains(t, proxy, "'ControlMaster=no'")
			assert.Contains(t, proxy, "'ControlPath=none'")
			assert.NotContains(t, proxy, "accept-new")

			args := strings.Join(rumptyssh.BuildSSHArgsForTest(proxy, tt.session, &rumptyssh.Options{Command: []string{"true"}}), " ")
			persistent, err := rumptyssh.KnownHostsFileForTest()
			require.NoError(t, err)
			assert.Contains(t, args, "-o UserKnownHostsFile="+persistent+" -o StrictHostKeyChecking=accept-new")
		})
	}
}

func TestWriteSessionKeys_noHostCAFallsBack(t *testing.T) {
	t.Parallel()
	key, err := rumptyssh.NewKeyPair()
	require.NoError(t, err)
	session := hostCASession(22)

	keyPath, _, knownHosts, cleanup, err := rumptyssh.WriteSessionKeysForTest(key, session)
	require.NoError(t, err)
	defer cleanup()
	assert.Empty(t, knownHosts)

	proxy := rumptyssh.BuildProxyCommandForTest("/usr/bin/ssh", session, keyPath, keyPath+"-cert.pub")
	assert.Contains(t, proxy, "'StrictHostKeyChecking=accept-new'")
	assert.NotContains(t, proxy, "StrictHostKeyChecking=yes")
	assert.NotContains(t, proxy, "GlobalKnownHostsFile")
}

func TestBuildProxyCommand_knownHostsPathWithSpaces(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell quoting")
	}
	t.Parallel()
	_, ca := testCAKey(t)
	proxy := rumptyssh.BuildProxyCommandWithKnownHostsForTest("/usr/bin/ssh", hostCASession(22, ca), "/k", "/c", "/tmp/my dir/known_hosts")
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", "printf '[%s]\\n' "+strings.ReplaceAll(strings.TrimPrefix(proxy, "'/usr/bin/ssh' "), "%%", "%")).Output() //nolint:gosec // prints the generated arguments on purpose
	require.NoError(t, err)
	assert.Contains(t, string(out), `[UserKnownHostsFile="/tmp/my dir/known_hosts"]`)
}

func TestValidateSession_hostCAKeys(t *testing.T) {
	t.Parallel()
	ca, good := testCAKey(t)
	host, _ := testCAKey(t)
	cert := &ssh.Certificate{
		Key:             host.PublicKey(),
		CertType:        ssh.HostCert,
		ValidPrincipals: []string{"ssh.example.com"},
		ValidBefore:     ssh.CertTimeInfinity,
	}
	require.NoError(t, cert.SignCert(rand.Reader, ca))
	certLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(cert)))

	require.NoError(t, rumptyssh.ValidateSessionForTest(hostCASession(22, good)))
	require.NoError(t, rumptyssh.ValidateSessionForTest(hostCASession(22, good+" comment")))
	require.NoError(t, rumptyssh.ValidateSessionForTest(hostCASession(22)))

	for name, line := range map[string]string{
		"empty":        "",
		"garbage":      "not a key",
		"certificate":  certLine,
		"options":      "cert-authority " + good,
		"two lines":    good + "\n@cert-authority * " + good,
		"carriage ret": good + "\r@cert-authority * " + good,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := rumptyssh.ValidateSessionForTest(hostCASession(22, good, line))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "host_ca_public_keys")
		})
	}
}

func TestSSHRunError_edgeHostKeyFailure(t *testing.T) {
	t.Parallel()
	_, ca := testCAKey(t)
	runErr := errors.New("exit status 255")

	edgeFailures := map[string]string{
		"unsigned key, port 22": "No ED25519 host key is known for ssh.example.com and you have requested strict checking.\nHost key verification failed.\n",
		"unsigned key, custom port": "No ED25519 host key is known for [ssh.example.com]:2222 and you have requested strict checking.\n" +
			"Host key verification failed.\n",
		"wrong principal": "Certificate invalid: name is not a listed principal\nNo ED25519 host key is known for ssh.example.com and you have requested strict checking.\n" +
			"Host key verification failed.\n",
	}
	for name, stderr := range edgeFailures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			port := 22
			if strings.Contains(stderr, ":2222") {
				port = 2222
			}
			err := rumptyssh.SSHRunErrorForTest(runErr, stderr, hostCASession(port, ca))
			var hostErr *rumptyssh.EdgeHostKeyError
			require.ErrorAs(t, err, &hostErr)
			assert.Contains(t, err.Error(), "Couldn't verify the Rumpty SSH server's identity (ssh.example.com)")
			assert.Contains(t, err.Error(), "can mean the connection is being intercepted")
			assert.False(t, hostErr.Expired)

			err = rumptyssh.SSHRunErrorForTest(runErr, stderr, hostCASession(port))
			assert.NotErrorAs(t, err, &hostErr, "no CA means no strict check, so no interception error")
		})
	}

	vmChanged := "Host key for my-vm has changed and you have requested strict checking.\nHost key verification failed.\n"
	err := rumptyssh.SSHRunErrorForTest(runErr, vmChanged, hostCASession(22, ca))
	var hostErr *rumptyssh.EdgeHostKeyError
	assert.NotErrorAs(t, err, &hostErr, "a changed VM key is not an edge failure")

	err = rumptyssh.SSHRunErrorForTest(runErr, "Permission denied (publickey).\n", hostCASession(22, ca))
	assert.NotErrorAs(t, err, &hostErr)

	err = rumptyssh.SSHRunErrorForTest(runErr, "Certificate invalid: name is not a listed principal\nHost key verification failed.\n", hostCASession(22, ca))
	assert.NotErrorAs(t, err, &hostErr, "a certificate problem without the edge host is not an edge failure")

	expired := "Certificate invalid: expired\nNo ED25519 host key is known for ssh.example.com and you have requested strict checking.\nHost key verification failed.\n"
	err = rumptyssh.SSHRunErrorForTest(runErr, expired, hostCASession(22, ca))
	require.ErrorAs(t, err, &hostErr)
	assert.True(t, hostErr.Expired)
	assert.Contains(t, err.Error(), "has expired or isn't valid yet")
	assert.NotContains(t, err.Error(), "intercepted")
}

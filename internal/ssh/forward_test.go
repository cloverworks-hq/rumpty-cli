package ssh_test

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
	rumptyssh "github.com/cloverworks-hq/rumpty-cli/internal/ssh"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestParseForward(t *testing.T) {
	t.Parallel()

	tests := []struct {
		spec string
		want rumptyssh.Forward
	}{
		{"5432:5432", rumptyssh.Forward{LocalPort: 5432, RemoteHost: "localhost", RemotePort: 5432}},
		{"8080:80", rumptyssh.Forward{LocalPort: 8080, RemoteHost: "localhost", RemotePort: 80}},
		{"1:65535", rumptyssh.Forward{LocalPort: 1, RemoteHost: "localhost", RemotePort: 65535}},
		{"8080:10.0.0.5:80", rumptyssh.Forward{LocalPort: 8080, RemoteHost: "10.0.0.5", RemotePort: 80}},
		{"6380:cache.internal:6379", rumptyssh.Forward{LocalPort: 6380, RemoteHost: "cache.internal", RemotePort: 6379}},
		{"8080:[::1]:80", rumptyssh.Forward{LocalPort: 8080, RemoteHost: "::1", RemotePort: 80}},
	}
	for _, tt := range tests {
		got, err := rumptyssh.ParseForward(tt.spec)
		require.NoError(t, err, tt.spec)
		assert.Equal(t, tt.want, got, tt.spec)
	}
}

func TestParseForward_rejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		spec string
		want string
	}{
		{"", "use <local>:<remote>"},
		{"5432", "use <local>:<remote>"},
		{"5432:", "use <local>:<remote>"},
		{":5432", "use <local>:<remote>"},
		{"a:5432", "use <local>:<remote>"},
		{"5432:b", "use <local>:<remote>"},
		{"-1:5432", "use <local>:<remote>"},
		{" 5432:5432", "use <local>:<remote>"},
		{"127.0.0.1:8080:80", "use <local>:<remote>"},
		{"8080:::1:80", "use <local>:<remote>"},
		{"0:5432", "local port 0 is not between 1 and 65535"},
		{"70000:5432", "local port 70000 is not between 1 and 65535"},
		{"5432:0", "remote port 0 is not between 1 and 65535"},
		{"5432:99999999999999999999", "remote port 99999999999999999999 is not between 1 and 65535"},
		{"8080:80:90", `"80" is not a host name`},
		{"8080:-oProxyCommand=x:80", "is not a host name"},
		{"8080:a b:80", "is not a host name"},
		{"8080:[10.0.0.5]:80", "is not an IPv6 address"},
		{"8080:[]:80", "is not an IPv6 address"},
	}
	for _, tt := range tests {
		_, err := rumptyssh.ParseForward(tt.spec)
		assert.ErrorContains(t, err, tt.want, "%q", tt.spec)
	}
}

func TestParseForwards(t *testing.T) {
	t.Parallel()

	forwards, err := rumptyssh.ParseForwards([]string{"8080:80", "5433:5432"})
	require.NoError(t, err)
	require.Len(t, forwards, 2)
	assert.Equal(t, 5433, forwards[1].LocalPort)

	_, err = rumptyssh.ParseForwards([]string{"8080:80", "8080:81"})
	require.ErrorContains(t, err, "local port 8080 is used twice")

	_, err = rumptyssh.ParseForwards([]string{"8080:80", "nope"})
	require.ErrorContains(t, err, `invalid port mapping "nope"`)
}

func TestBuildSSHArgs_forward(t *testing.T) {
	t.Parallel()

	session := &api.CertResponse{Username: "ubuntu", VMSlug: "my-vm"}
	forwards, err := rumptyssh.ParseForwards([]string{"5432:5432", "8080:[::1]:80"})
	require.NoError(t, err)
	args := rumptyssh.BuildSSHArgsForTest("proxy", session, &rumptyssh.Options{Forwards: forwards, IdentityFile: "/keys/id"})
	joined := " " + strings.Join(args, " ") + " "

	for _, want := range []string{
		" -N ", " -T ",
		" -o ExitOnForwardFailure=yes ",
		" -o ControlMaster=no ",
		" -o ControlPath=none ",
		" -o ServerAliveInterval=15 ",
		" -o ServerAliveCountMax=3 ",
		" -o PermitLocalCommand=yes ",
		" -o LocalCommand=echo rumpty-forward-ready ",
		" -L 127.0.0.1:5432:localhost:5432 ",
		" -L 127.0.0.1:8080:[::1]:80 ",
		" -o LogLevel=INFO ",
		" -i /keys/id ",
		" -o ProxyCommand=proxy ",
	} {
		assert.Contains(t, joined, want)
	}
	// A key passphrase prompt must still work, and no shell is opened.
	assert.NotContains(t, args, "BatchMode=yes")
	assert.NotContains(t, args, "RequestTTY=yes")
	assert.NotContains(t, args, "LogLevel=ERROR")
	assert.Equal(t, []string{"--", "ubuntu@my-vm"}, args[len(args)-2:])

	debug := rumptyssh.BuildSSHArgsForTest("proxy", session, &rumptyssh.Options{Forwards: forwards, Debug: true})
	assert.Contains(t, debug, "-vvv")
	assert.NotContains(t, debug, "LogLevel=INFO")
}

// listen occupies a local port until the test ends.
func listen(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)
	return addr.Port
}

// freePort returns a local port that nothing is listening on.
func freePort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)
	require.NoError(t, listener.Close())
	return addr.Port
}

func TestPortForward_localPortInUse(t *testing.T) {
	t.Parallel()

	port := listen(t)
	// The mock expects no calls: the port is checked before anything else.
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		APIClient: mocks.NewMockClientAPI(gomock.NewController(t)),
	}
	forwards := []rumptyssh.Forward{{LocalPort: port, RemoteHost: "localhost", RemotePort: 5432}}

	err := rumptyssh.PortForward(t.Context(), rt, "my-vm", forwards, nil)
	require.ErrorContains(t, err, "local port "+strconv.Itoa(port)+" is already in use")
	assert.ErrorContains(t, err, ":5432")
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeSSH puts a shell script named ssh first on PATH and returns a runtime
// whose API issues a certificate, plus what rumpty prints and the arguments
// ssh received.
func fakeSSH(t *testing.T, script string) (rt *app.Runtime, out *lockedBuffer, argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a shell script")
	}
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\n" + script + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ssh"), []byte(body), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	rumptyssh.ResetCertCacheForTest()
	t.Cleanup(rumptyssh.ResetCertCacheForTest)

	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().IssueSSHCert(gomock.Any(), "acme", gomock.Any()).Return(api.CertResponse{
		Certificate: "cert",
		EdgeHost:    "edge.example",
		EdgePort:    22,
		RouterUser:  "router",
		Username:    "ubuntu",
		VMSlug:      "my-vm",
	}, nil)

	out = &lockedBuffer{}
	rt = &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{ErrOut: out},
		APIClient: mock,
	}
	return rt, out, argsFile
}

func TestPortForward_runsUntilInterrupted(t *testing.T) {
	rt, out, argsFile := fakeSSH(t, "trap 'exit 255' INT\necho rumpty-forward-ready\nwhile :; do sleep 0.05; done")
	port := strconv.Itoa(freePort(t))
	forwards, err := rumptyssh.ParseForwards([]string{port + ":5432"})
	require.NoError(t, err)

	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	done := make(chan error, 1)
	go func() { done <- rumptyssh.PortForward(ctx, rt, "my-vm", forwards, nil) }()

	require.Eventually(t, func() bool {
		return strings.Contains(out.String(), "Press Ctrl-C to stop.")
	}, 30*time.Second, 10*time.Millisecond)
	assert.Contains(t, out.String(), "Forwarding 127.0.0.1:"+port+" to port 5432 on my-vm")
	select {
	case err := <-done:
		t.Fatalf("returned before Ctrl-C: %v", err)
	default:
	}

	interrupt()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("did not stop after Ctrl-C")
	}
	assert.Contains(t, out.String(), "Stopped forwarding.")

	args, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Contains(t, string(args), "-L\n127.0.0.1:"+port+":localhost:5432\n")
}

func TestPortForward_sshFails(t *testing.T) {
	rt, out, _ := fakeSSH(t, "exit 255")
	forwards := []rumptyssh.Forward{{LocalPort: freePort(t), RemoteHost: "localhost", RemotePort: 80}}

	err := rumptyssh.PortForward(t.Context(), rt, "my-vm", forwards, nil)
	var exit *rumptyssh.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 255, exit.Code)
	assert.NotContains(t, out.String(), "Forwarding 127.0.0.1")
	assert.NotContains(t, out.String(), "Stopped forwarding.")
}

func TestPortForward_connectionCloses(t *testing.T) {
	rt, _, _ := fakeSSH(t, "echo rumpty-forward-ready\nexit 0")
	forwards := []rumptyssh.Forward{{LocalPort: freePort(t), RemoteHost: "localhost", RemotePort: 80}}

	err := rumptyssh.PortForward(t.Context(), rt, "my-vm", forwards, nil)
	require.ErrorContains(t, err, "the connection to my-vm closed")
}

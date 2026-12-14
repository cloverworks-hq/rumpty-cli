package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	// localBindAddress keeps a forwarded port private to this computer, so
	// other machines on the same network cannot use the tunnel.
	localBindAddress = "127.0.0.1"
	// forwardReadyMarker is printed by ssh's LocalCommand, which runs once the
	// connection is up and the local ports are listening.
	forwardReadyMarker = "rumpty-forward-ready"
	// interruptGrace is how long to wait for our own Ctrl-C handling after ssh
	// exits: the terminal sends Ctrl-C to ssh and to rumpty at the same time.
	interruptGrace = 300 * time.Millisecond
)

// Windows reports these instead of the Unix error numbers.
const (
	wsaEACCES     = syscall.Errno(10013)
	wsaEADDRINUSE = syscall.Errno(10048)
)

// Forward is one local port forwarded to a port that the VM can reach.
type Forward struct {
	LocalPort int
	// RemoteHost is resolved on the VM, so "localhost" is the VM itself.
	RemoteHost string
	RemotePort int
}

var (
	forwardPattern     = regexp.MustCompile(`^([0-9]+):(?:(\[[^\]]*\]|[^:\[\]]+):)?([0-9]+)$`)
	forwardHostPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// ParseForward reads <local>:<remote> or <local>:<host>:<remote>. An IPv6
// host is written in brackets, as in 8080:[::1]:80.
func ParseForward(spec string) (Forward, error) {
	m := forwardPattern.FindStringSubmatch(spec)
	if m == nil {
		return Forward{}, fmt.Errorf("invalid port mapping %q; use <local>:<remote>, for example 5432:5432", spec)
	}
	local, err := parsePort(m[1])
	if err != nil {
		return Forward{}, fmt.Errorf("invalid port mapping %q: local %w", spec, err)
	}
	remote, err := parsePort(m[3])
	if err != nil {
		return Forward{}, fmt.Errorf("invalid port mapping %q: remote %w", spec, err)
	}
	host := m[2]
	switch {
	case host == "":
		host = "localhost"
	case strings.HasPrefix(host, "["):
		host = strings.Trim(host, "[]")
		if ip := net.ParseIP(host); ip == nil || !strings.Contains(host, ":") {
			return Forward{}, fmt.Errorf("invalid port mapping %q: %q is not an IPv6 address", spec, host)
		}
	case !forwardHostPattern.MatchString(host) || strings.Trim(host, "0123456789") == "":
		// A host made only of digits is a port typed in the wrong place.
		return Forward{}, fmt.Errorf("invalid port mapping %q: %q is not a host name", spec, host)
	}
	return Forward{LocalPort: local, RemoteHost: host, RemotePort: remote}, nil
}

func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("port %s is not between 1 and 65535", s)
	}
	return n, nil
}

// ParseForwards reads several mappings. Each local port can be used once.
func ParseForwards(specs []string) ([]Forward, error) {
	forwards := make([]Forward, 0, len(specs))
	seen := map[int]bool{}
	for _, spec := range specs {
		f, err := ParseForward(spec)
		if err != nil {
			return nil, err
		}
		if seen[f.LocalPort] {
			return nil, fmt.Errorf("local port %d is used twice", f.LocalPort)
		}
		seen[f.LocalPort] = true
		forwards = append(forwards, f)
	}
	return forwards, nil
}

func (f Forward) localAddress() string {
	return net.JoinHostPort(localBindAddress, strconv.Itoa(f.LocalPort))
}

// sshSpec is the value for ssh's -L option.
func (f Forward) sshSpec() string {
	return f.localAddress() + ":" + net.JoinHostPort(f.RemoteHost, strconv.Itoa(f.RemotePort))
}

// CheckLocalPorts reports the first local port that cannot be listened on, so
// the user hears about it before anything is requested from the API.
func CheckLocalPorts(forwards []Forward) error {
	var config net.ListenConfig
	for _, f := range forwards {
		listener, err := config.Listen(context.Background(), "tcp4", f.localAddress())
		if err != nil {
			return localPortError(f, err)
		}
		if err := listener.Close(); err != nil {
			return fmt.Errorf("release local port %d: %w", f.LocalPort, err)
		}
	}
	return nil
}

func localPortError(f Forward, err error) error {
	var errno syscall.Errno
	isErrno := errors.As(err, &errno)
	switch {
	case errors.Is(err, syscall.EADDRINUSE) || (isErrno && errno == wsaEADDRINUSE):
		return fmt.Errorf("local port %d is already in use; stop what is using it or pick another local port, for example %s",
			f.LocalPort, otherMapping(f))
	case errors.Is(err, fs.ErrPermission) || (isErrno && errno == wsaEACCES):
		return fmt.Errorf("no permission to use local port %d (ports below 1024 usually need administrator rights); pick another local port, for example %s",
			f.LocalPort, otherMapping(f))
	default:
		return fmt.Errorf("cannot use local port %d: %w", f.LocalPort, err)
	}
}

// otherMapping suggests the same destination on a different local port.
func otherMapping(f Forward) string {
	local := f.LocalPort + 10000
	if local > 65535 {
		local = f.LocalPort - 10000
	}
	spec := strconv.Itoa(local) + ":"
	if f.RemoteHost != "localhost" {
		spec += net.JoinHostPort(f.RemoteHost, strconv.Itoa(f.RemotePort))
		return spec
	}
	return spec + strconv.Itoa(f.RemotePort)
}

// PortForward forwards local ports to a VM until ctx is cancelled (Ctrl-C).
func PortForward(ctx context.Context, rt *app.Runtime, ref string, forwards []Forward, opts *Options) error {
	if len(forwards) == 0 {
		return errors.New("at least one port mapping is required")
	}
	if err := CheckLocalPorts(forwards); err != nil {
		return err
	}
	vmRef, err := resolveVMRef(ctx, rt, ref)
	if err != nil {
		return unlessInterrupted(ctx, err)
	}
	if opts == nil {
		opts = &Options{}
	}
	opts.Forwards = forwards
	w := rt.ErrOut()
	opts.OnReady = func() {
		for _, f := range forwards {
			fmt.Fprintln(w, term.Success(w, describeForward(f, vmRef)))
		}
		fmt.Fprintln(w, term.Muted(w, "Press Ctrl-C to stop."))
	}
	if err := connect(ctx, rt, vmRef, opts); err != nil {
		return unlessInterrupted(ctx, err)
	}
	fmt.Fprintln(w, term.Muted(w, "Stopped forwarding."))
	return nil
}

// unlessInterrupted drops an error caused by pressing Ctrl-C while connecting.
func unlessInterrupted(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	return err
}

func describeForward(f Forward, vmRef string) string {
	if f.RemoteHost == "localhost" {
		return fmt.Sprintf("Forwarding %s to port %d on %s", f.localAddress(), f.RemotePort, vmRef)
	}
	return fmt.Sprintf("Forwarding %s to %s through %s", f.localAddress(),
		net.JoinHostPort(f.RemoteHost, strconv.Itoa(f.RemotePort)), vmRef)
}

// forwardArgs are the ssh options that make a connection only forward ports.
func forwardArgs(forwards []Forward) []string {
	args := []string{
		"-N", "-T",
		// Stop instead of staying connected with a port that does not work.
		"-o", "ExitOnForwardFailure=yes",
		// A shared connection from ~/.ssh/config would outlive Ctrl-C.
		"-o", "ControlMaster=no",
		"-o", "ControlPath=none",
		// Notice a dead connection within about 45 seconds.
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-o", "PermitLocalCommand=yes",
		"-o", "LocalCommand=echo " + forwardReadyMarker,
	}
	for _, f := range forwards {
		args = append(args, "-L", f.sshSpec())
	}
	return args
}

// runForward runs ssh until ctx is cancelled or the connection ends.
func runForward(ctx context.Context, sshBin string, args []string, session *api.CertResponse, opts *Options) error {
	cmd := exec.CommandContext(ctx, sshBin, args...)
	// Ask ssh to stop rather than killing it, so it can close the connection.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill() // Windows cannot send an interrupt
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = os.Stdin // for a key passphrase prompt
	cmd.Stdout = &readyWriter{onReady: opts.OnReady, rest: os.Stderr}
	var errTail tailBuffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &errTail)

	err := cmd.Run()
	if interrupted(ctx) {
		return nil
	}
	if err != nil {
		return sshRunError(err, errTail.String(), session, opts)
	}
	return fmt.Errorf("the connection to %s closed", session.VMSlug)
}

func interrupted(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(interruptGrace):
		return false
	}
}

// readyWriter calls onReady once when ssh prints the ready marker, and passes
// anything else ssh writes to stdout on to rest.
type readyWriter struct {
	onReady func()
	rest    io.Writer
	buf     []byte
	ready   bool
}

func (w *readyWriter) Write(p []byte) (int, error) {
	if w.ready {
		_, err := w.rest.Write(p)
		return len(p), err
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := w.buf[:i+1]
		w.buf = w.buf[i+1:]
		if strings.TrimSpace(string(line)) == forwardReadyMarker {
			w.ready = true
			if w.onReady != nil {
				w.onReady()
			}
			_, err := w.rest.Write(w.buf)
			w.buf = nil
			return len(p), err
		}
		if _, err := w.rest.Write(line); err != nil {
			return len(p), err
		}
	}
}

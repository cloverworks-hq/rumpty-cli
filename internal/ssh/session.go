package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("ssh exited with status %d", e.Code)
}

type KeyPair struct {
	Public  ed25519.PublicKey
	Private ed25519.PrivateKey
}

type Options struct {
	GuestUser    string
	IdentityFile string
	Debug        bool
	Command      []string
	AllocateTTY  bool
	Stdin        io.Reader
	// Forwards makes the connection only forward ports, with no shell or command.
	Forwards []Forward
	// OnReady is called once the forwarded ports are listening.
	OnReady func()
}

func (o *Options) Interactive() bool {
	return o == nil || len(o.Command) == 0
}

func (o *Options) forwarding() bool {
	return o != nil && len(o.Forwards) > 0
}

func Open(ctx context.Context, rt *app.Runtime, ref string, opts *Options) error {
	vmRef, err := resolveVMRef(ctx, rt, ref)
	if err != nil {
		return err
	}
	return connect(ctx, rt, vmRef, opts)
}

func Exec(ctx context.Context, rt *app.Runtime, ref string, command []string, opts *Options) error {
	vmRef, err := resolveVMRef(ctx, rt, ref)
	if err != nil {
		return err
	}
	if opts == nil {
		opts = &Options{}
	}
	opts.Command = command
	return connect(ctx, rt, vmRef, opts)
}

func connect(ctx context.Context, rt *app.Runtime, vmRef string, opts *Options) error {
	var spin *term.Spinner
	if opts == nil || !opts.Debug {
		spin = term.StartSpinner(rt.ErrOut(), prepareStatus(vmRef, opts))
	}
	defer stopSpinner(spin)

	key, session, err := obtainSession(ctx, rt, vmRef, opts)
	if err != nil {
		return err
	}
	rumptylog.Debug("connecting with ssh", "host", session.EdgeHost, "port", session.EdgePort, "router_user", session.RouterUser)
	spin.Update(openStatus(session.Username, opts))
	return Dial(ctx, &session, key, opts, spin)
}

func prepareStatus(vmRef string, opts *Options) string {
	if opts.forwarding() {
		return fmt.Sprintf("Preparing port forwarding to %s", vmRef)
	}
	if opts != nil && len(opts.Command) > 0 {
		return fmt.Sprintf("Preparing remote command for %s", vmRef)
	}
	return fmt.Sprintf("Preparing SSH access for %s", vmRef)
}

func openStatus(username string, opts *Options) string {
	if opts.forwarding() {
		return fmt.Sprintf("Connecting as %s", username)
	}
	if opts != nil && len(opts.Command) > 0 {
		return fmt.Sprintf("Running remote command as %s", username)
	}
	return fmt.Sprintf("Opening SSH session as %s", username)
}

func obtainSession(ctx context.Context, rt *app.Runtime, vmRef string, opts *Options) (KeyPair, api.CertResponse, error) {
	workspace := strings.TrimSpace(rt.Config.Workspace)
	apiURL := strings.TrimSpace(rt.Config.APIURL)
	user := guestUser(opts)

	if key, session, ok := sessionCache.get(apiURL, workspace, vmRef, user); ok && validateSession(&session) == nil {
		rumptylog.Debug("reusing cached ssh certificate", "vm", vmRef, "workspace", workspace)
		return key, session, nil
	}

	key, err := NewKeyPair()
	if err != nil {
		return KeyPair{}, api.CertResponse{}, err
	}
	pubLine, err := key.AuthorizedKeyLine()
	if err != nil {
		return KeyPair{}, api.CertResponse{}, err
	}

	rumptylog.Debug("requesting SSH certificate", "vm", vmRef, "workspace", workspace)
	session, err := rt.API().IssueSSHCert(ctx, workspace, api.CertRequest{
		VM:        vmRef,
		Username:  user,
		PublicKey: pubLine,
	})
	if err != nil {
		return KeyPair{}, api.CertResponse{}, err
	}
	if err := validateSession(&session); err != nil {
		return KeyPair{}, api.CertResponse{}, err
	}
	sessionCache.put(apiURL, workspace, vmRef, user, key, &session)
	return key, session, nil
}

func guestUser(opts *Options) string {
	if opts == nil {
		return ""
	}
	return strings.TrimSpace(opts.GuestUser)
}

func stopSpinner(spin *term.Spinner) {
	if spin != nil {
		spin.Stop()
	}
}

func NewKeyPair() (KeyPair, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, fmt.Errorf("generate temporary ssh key: %w", err)
	}
	return KeyPair{Public: public, Private: private}, nil
}

func (k KeyPair) AuthorizedKeyLine() (string, error) {
	sshPublicKey, err := ssh.NewPublicKey(k.Public)
	if err != nil {
		return "", fmt.Errorf("encode temporary ssh public key: %w", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublicKey))), nil
}

func Dial(ctx context.Context, session *api.CertResponse, key KeyPair, opts *Options, spin *term.Spinner) error {
	defer stopSpinner(spin)

	sshBin, err := SSHBinPath()
	if err != nil {
		return err
	}

	files, cleanup, err := writeSessionKeys(key, session)
	if err != nil {
		return err
	}
	defer cleanup()

	proxyCommand := buildProxyCommand(sshBin, session, files, opts != nil && opts.Debug)
	args := buildSSHArgs(proxyCommand, session, opts)
	if opts.forwarding() {
		stopSpinner(spin) // before ssh can ask for a passphrase
		return runForward(ctx, sshBin, args, session, opts)
	}

	cmd := exec.CommandContext(ctx, sshBin, args...)
	if opts.Interactive() {
		cmd.Stdin = os.Stdin
	} else if opts != nil && opts.Stdin != nil {
		cmd.Stdin = opts.Stdin
	}

	stopSpinner(spin)
	cmd.Stdout = os.Stdout
	var errTail tailBuffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &errTail)

	if err := cmd.Run(); err != nil {
		return sshRunError(err, errTail.String(), session, opts)
	}
	return nil
}

type tailBuffer struct {
	buf []byte
}

const tailBufferMax = 8 * 1024

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailBufferMax {
		t.buf = t.buf[len(t.buf)-tailBufferMax:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

type EdgeHostKeyError struct {
	Host    string
	Expired bool
}

func (e *EdgeHostKeyError) Error() string {
	if e.Expired {
		return "Couldn't verify the Rumpty SSH server's identity (" + e.Host + "): its host certificate has expired or isn't valid yet. " +
			"The connection was stopped before anything was sent. Check that your computer's clock is right; if it is, contact Rumpty support."
	}
	return "Couldn't verify the Rumpty SSH server's identity (" + e.Host + "): its host key isn't signed by a host CA the Rumpty API listed. " +
		"This can mean the connection is being intercepted, so the connection was stopped before anything was sent. " +
		"Check your network, proxy or DNS and retry; contact Rumpty support if it keeps happening."
}

func sshRunError(err error, sshStderr string, session *api.CertResponse, opts *Options) error {
	if edgeHostKeyFailed(sshStderr, session) {
		return &EdgeHostKeyError{
			Host:    session.EdgeHost,
			Expired: strings.Contains(sshStderr, "Certificate invalid: expired") || strings.Contains(sshStderr, "Certificate invalid: not yet valid"),
		}
	}
	printHostKeyMismatchHint(sshStderr, session.VMSlug)
	printPublicKeyHint(sshStderr, session, opts)
	return wrapRunErr(err)
}

func edgeHostKeyFailed(sshStderr string, session *api.CertResponse) bool {
	if len(session.HostCAPublicKeys) == 0 || !strings.Contains(sshStderr, "Host key verification failed") {
		return false
	}
	pattern := edgeHostPattern(session.EdgeHost, session.EdgePort)
	for _, line := range strings.Split(sshStderr, "\n") {
		if strings.Contains(line, "host key for "+pattern+" ") ||
			strings.Contains(line, "host key is known for "+pattern+" ") {
			return true
		}
	}
	return false
}

func printHostKeyMismatchHint(sshStderr, vmSlug string) {
	if !strings.Contains(sshStderr, "Host key verification failed") &&
		!strings.Contains(sshStderr, "REMOTE HOST IDENTIFICATION HAS CHANGED") {
		return
	}
	path, err := knownHostsFile()
	if err != nil {
		return
	}
	fmt.Fprintf(os.Stderr,
		"\nThe saved host key for %q no longer matches the VM.\n"+
			"If this VM was rebuilt or recreated, that is expected. Remove the stale entry and retry:\n\n"+
			"  ssh-keygen -R %s -f %s\n\n",
		vmSlug, vmSlug, path)
}

func printPublicKeyHint(sshStderr string, session *api.CertResponse, opts *Options) {
	if !strings.Contains(sshStderr, session.VMSlug+": Permission denied (publickey)") {
		return
	}
	hint := "\nThe VM didn't accept any of your SSH keys. Keys are added to a VM when it is created,\n" +
		"so pass the private key that matches one of them with -i ~/.ssh/<key>.\n"
	if opts != nil && strings.TrimSpace(opts.IdentityFile) != "" {
		hint = "\nThe VM didn't accept the key from -i " + opts.IdentityFile + ". Keys are added to a VM when it is created;\n" +
			"check that this key was one of them.\n"
	}
	fmt.Fprintln(os.Stderr, term.Muted(os.Stderr, hint)) //nolint:gosec // terminal output, not HTML
}

func wrapRunErr(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &ExitError{Code: exitErr.ExitCode()}
	}
	return err
}

type sessionFiles struct {
	keyPath        string
	certPath       string
	edgeKnownHosts string
}

func writeSessionKeys(key KeyPair, session *api.CertResponse) (files sessionFiles, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "rumpty-ssh-*")
	if err != nil {
		return sessionFiles{}, nil, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }

	files.keyPath = filepath.Join(dir, "id_ed25519")
	files.certPath = files.keyPath + "-cert.pub"

	block, err := ssh.MarshalPrivateKey(key.Private, "rumpty-temporary")
	if err != nil {
		cleanup()
		return sessionFiles{}, nil, fmt.Errorf("marshal temporary private key: %w", err)
	}
	if err := os.WriteFile(files.keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		cleanup()
		return sessionFiles{}, nil, fmt.Errorf("write temporary private key: %w", err)
	}
	if err := os.WriteFile(files.certPath, []byte(session.Certificate), 0o600); err != nil {
		cleanup()
		return sessionFiles{}, nil, fmt.Errorf("write temporary certificate: %w", err)
	}

	if len(session.HostCAPublicKeys) == 0 {
		rumptylog.Debug("the API sent no SSH host CA, so the edge host key is trusted on first use", "host", session.EdgeHost)
		return files, cleanup, nil
	}
	knownHosts, err := edgeKnownHosts(session)
	if err != nil {
		cleanup()
		return sessionFiles{}, nil, fmt.Errorf("ssh host CA from the API: %w", err)
	}
	files.edgeKnownHosts = filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(files.edgeKnownHosts, knownHosts, 0o600); err != nil {
		cleanup()
		return sessionFiles{}, nil, fmt.Errorf("write temporary known_hosts: %w", err)
	}
	return files, cleanup, nil
}

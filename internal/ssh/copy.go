package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	rumptylog "github.com/cloverworks-hq/rumpty-cli/internal/log"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type copySession struct {
	sshBin       string
	proxyCommand string
	session      *api.CertResponse
	paths        CopyPaths
	opts         *Options
	recursive    bool
	keyDir       string
	errOut       io.Writer
	showProgress bool
}

// Copy transfers files between the local machine and a workspace VM using rsync,
// falling back to scp when rsync is unavailable locally or on the VM.
func Copy(ctx context.Context, rt *app.Runtime, src, dest string, opts *Options, recursive bool) error {
	paths, err := ParseCopyPaths(src, dest)
	if err != nil {
		return err
	}

	vmRef, err := resolveVMRef(ctx, rt, paths.VMRef)
	if err != nil {
		return err
	}

	var spin *term.Spinner
	if opts == nil || !opts.Debug {
		spin = term.StartSpinner(rt.ErrOut(), "Preparing file transfer for "+vmRef)
	}
	defer stopSpinner(spin)

	key, session, err := obtainSession(ctx, rt, vmRef, opts)
	if err != nil {
		return err
	}

	sshBin, err := SSHBinPath()
	if err != nil {
		return err
	}

	files, cleanup, err := writeSessionKeys(key, &session)
	if err != nil {
		return err
	}
	defer cleanup()

	debug := opts != nil && opts.Debug
	proxyCommand := buildProxyCommand(sshBin, &session, files, debug)
	stopSpinner(spin)
	if !debug {
		term.Statusf(rt.ErrOut(), "Transferring files as %s", session.Username)
	}

	return copyWithFallback(ctx, rt, &copySession{
		sshBin:       sshBin,
		proxyCommand: proxyCommand,
		session:      &session,
		paths:        paths,
		opts:         opts,
		recursive:    copyRecursive(paths, recursive),
		keyDir:       filepath.Dir(files.keyPath),
		errOut:       rt.ErrOut(),
		showProgress: !debug && term.IsInteractive(os.Stdout),
	})
}

func copyWithFallback(ctx context.Context, rt *app.Runtime, cs *copySession) error {
	fallback, err := tryRsync(ctx, cs)
	if err != nil {
		return err
	}
	if fallback == "" {
		return nil
	}
	warnCopyFallback(rt, fallback)
	return runSCP(ctx, cs)
}

// tryRsync runs rsync when available. An empty fallback reason with nil error means
// success; a non-empty fallback reason means scp should be used instead.
func tryRsync(ctx context.Context, cs *copySession) (string, error) {
	rsyncBin, err := RsyncBinPath()
	if errors.Is(err, ErrRsyncNotFound) {
		return "rsync not found locally", nil
	}
	if err != nil {
		return "", err
	}

	wrapper, err := writeRsyncSSHWrapper(cs.keyDir, cs.sshBin, cs.proxyCommand, cs.opts)
	if err != nil {
		return "", err
	}

	progressFlag := ""
	label := "Copying files"
	if cs.showProgress {
		progressFlag = rsyncProgressFlag(ctx, rsyncBin)
		label = fmt.Sprintf("Connecting to %s", cs.session.VMSlug)
	}
	args := buildRsyncArgs(wrapper, cs.session, cs.paths, cs.opts, progressFlag)
	cmd := exec.CommandContext(ctx, rsyncBin, args...)

	spin := term.StartSpinner(cs.errOut, label)
	defer spin.Stop()
	cmd.Stdout = term.StopSpinnerOnWrite(os.Stdout, spin)

	var stderrBuf bytes.Buffer
	cmd.Stderr = io.MultiWriter(term.StopSpinnerOnWrite(os.Stderr, spin), &stderrBuf)

	if err := cmd.Run(); err != nil {
		if rsyncMissingOnRemote(stderrBuf.String()) {
			return "rsync not found on VM", nil
		}
		if edgeHostKeyFailed(stderrBuf.String(), cs.session) {
			return "", sshRunError(err, stderrBuf.String(), cs.session, cs.opts)
		}
		return "", wrapRunErr(err)
	}
	return "", nil
}

func warnCopyFallback(rt *app.Runtime, reason string) {
	fmt.Fprintf(rt.ErrOut(), "rumpty: %s, falling back to scp\n", reason)
	rumptylog.Warn("copy falling back to scp", "reason", reason)
}

func runSCP(ctx context.Context, cs *copySession) error {
	scpBin, err := SCPBinPath()
	if err != nil {
		return err
	}

	srcPath, destPath, args := buildSCPArgs(cs.proxyCommand, cs.session, cs.paths, cs.opts, cs.recursive)
	args = append(args, srcPath, destPath)
	cmd := exec.CommandContext(ctx, scpBin, args...)
	cmd.Stdout = os.Stdout
	var errTail tailBuffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &errTail)
	if err := cmd.Run(); err != nil {
		if edgeHostKeyFailed(errTail.String(), cs.session) {
			return sshRunError(err, errTail.String(), cs.session, cs.opts)
		}
		return wrapRunErr(err)
	}
	return nil
}

package ssh

import (
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

// buildProxyCommand returns the inner ssh invocation used as ProxyCommand for the edge hop.
// OpenSSH runs it through a shell and expands %-tokens in it, so every argument is
// quoted and literal % signs are doubled.
func buildProxyCommand(sshBin string, session *api.CertResponse, files sessionFiles, debug bool) string {
	args := []string{sshBin}
	args = append(args, quietSSHOptions(debug)...)
	args = append(args, edgeHostKeyOptions(files.edgeKnownHosts)...)
	args = append(args,
		"-i", files.keyPath,
		"-o", "CertificateFile="+files.certPath,
		"-o", "IdentitiesOnly=yes",
		"-o", "RequestTTY=no",
		"-T",
		"-p", strconv.Itoa(session.EdgePort),
		"--",
		session.RouterUser+"@"+session.EdgeHost,
	)
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	return strings.ReplaceAll(strings.Join(quoted, " "), "%", "%%")
}

// buildSSHArgs assembles arguments for the outer ssh process (VM hop).
func buildSSHArgs(proxyCommand string, session *api.CertResponse, opts *Options) []string {
	debug := opts != nil && opts.Debug
	args := []string{"-o", "ProxyCommand=" + proxyCommand, "-o", "CheckHostIP=no"}
	if opts.forwarding() && !debug {
		// ssh reports a connection the VM refused only at this level.
		args = append(args, "-o", "LogLevel=INFO")
	} else {
		args = append(args, quietSSHOptions(debug)...)
	}
	args = append(args, hostKeyOptions()...)
	if debug {
		args = append(args, "-vvv")
	}
	switch {
	case opts.forwarding():
		args = append(args, forwardArgs(opts.Forwards)...)
	case opts.Interactive():
		args = append(args, "-o", "RequestTTY=yes")
	default:
		args = append(args, "-T", "-o", "BatchMode=yes")
		if opts != nil && opts.AllocateTTY {
			args = append(args, "-t")
		}
	}
	if opts != nil && strings.TrimSpace(opts.IdentityFile) != "" {
		args = append(args,
			"-i", opts.IdentityFile,
			"-o", "IdentitiesOnly=yes",
		)
	}
	remote := session.Username + "@" + session.VMSlug
	args = append(args, "--", remote)
	if opts != nil && len(opts.Command) > 0 {
		args = append(args, remoteCommand(opts.Command))
	}
	return args
}

// remoteCommand builds the command string ssh hands to the VM's shell. A
// single argument is used as written, so `rumpty exec vm -- 'ls | wc -l'`
// keeps working as a shell command line. Several arguments are quoted one by
// one, so each reaches the remote program exactly as typed.
func remoteCommand(command []string) string {
	if len(command) == 1 {
		return command[0]
	}
	quoted := make([]string, len(command))
	for i, arg := range command {
		quoted[i] = posixQuote(arg)
	}
	return strings.Join(quoted, " ")
}

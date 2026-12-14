package ssh

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

var (
	sessionHostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:-]*$`)
	sessionNamePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)
)

// validateSession rejects certificate responses whose values could be read
// as shell syntax or ssh options when building the ssh command line.
func validateSession(s *api.CertResponse) error {
	fields := []struct {
		name, value string
		pattern     *regexp.Regexp
	}{
		{"edge_host", s.EdgeHost, sessionHostPattern},
		{"router_user", s.RouterUser, sessionNamePattern},
		{"username", s.Username, sessionNamePattern},
		{"vm_slug", s.VMSlug, sessionNamePattern},
	}
	for _, f := range fields {
		if !f.pattern.MatchString(f.value) {
			return fmt.Errorf("ssh certificate response has an invalid %s %q", f.name, f.value)
		}
	}
	if s.EdgePort < 1 || s.EdgePort > 65535 {
		return fmt.Errorf("ssh certificate response has an invalid edge_port %d", s.EdgePort)
	}
	for _, line := range s.HostCAPublicKeys {
		if _, err := parseHostCAKey(line); err != nil {
			return fmt.Errorf("ssh certificate response has an invalid host_ca_public_keys entry %q: %w", line, err)
		}
	}
	return nil
}

func parseHostCAKey(line string) (string, error) {
	if strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("more than one line")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return "", err
	}
	if len(options) > 0 || len(rest) > 0 {
		return "", fmt.Errorf("not a single public key")
	}
	if _, ok := key.(*ssh.Certificate); ok {
		return "", fmt.Errorf("a certificate, not a CA key")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

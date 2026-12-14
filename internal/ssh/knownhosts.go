package ssh

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func knownHostsFile() (string, error) {
	dir, err := credentials.Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create rumpty config dir: %w", err)
	}
	return filepath.Join(dir, "known_hosts"), nil
}

func edgeHostPattern(host string, port int) string {
	if port == 22 {
		return host
	}
	return "[" + host + "]:" + strconv.Itoa(port)
}

func edgeKnownHosts(session *api.CertResponse) ([]byte, error) {
	var b strings.Builder
	pattern := edgeHostPattern(session.EdgeHost, session.EdgePort)
	for _, line := range session.HostCAPublicKeys {
		key, err := parseHostCAKey(line)
		if err != nil {
			return nil, err
		}
		b.WriteString("@cert-authority " + pattern + " " + key + "\n")
	}
	return []byte(b.String()), nil
}

func edgeHostKeyOptions(knownHosts string) []string {
	if knownHosts == "" {
		return hostKeyOptions()
	}
	if strings.ContainsAny(knownHosts, " \t") {
		knownHosts = `"` + knownHosts + `"`
	}
	return []string{
		"-o", "UserKnownHostsFile=" + knownHosts,
		"-o", "GlobalKnownHostsFile=" + knownHosts,
		"-o", "StrictHostKeyChecking=yes",
		"-o", "UpdateHostKeys=no",
		"-o", "CheckHostIP=no",
		"-o", "VerifyHostKeyDNS=no",
		"-o", "ControlMaster=no",
		"-o", "ControlPath=none",
	}
}

func hostKeyOptions() []string {
	path, err := knownHostsFile()
	if err != nil {
		return nil
	}
	return []string{
		"-o", "UserKnownHostsFile=" + path,
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UpdateHostKeys=yes",
	}
}

func quietSSHOptions(debug bool) []string {
	if debug {
		return nil
	}
	return []string{
		"-o", "LogLevel=ERROR",
	}
}

package source

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

const (
	MaxPort     = 65535
	defaultPort = 8080
	dockerfile  = "Dockerfile"
	packageJSON = "package.json"
	startScript = "start"
)

var (
	exposePattern = regexp.MustCompile(`(?i)^\s*EXPOSE\s+(\d+)`)
	portPattern   = regexp.MustCompile(`\bPORT=(\d+)`)
)

func ValidPort(port int) bool {
	return port >= 1 && port <= MaxPort
}

func DetectPort(dir string) int {
	if port, ok := FindPort(dir); ok {
		return port
	}
	return defaultPort
}

func FindPort(dir string) (int, bool) {
	if port, ok := dockerfilePort(filepath.Join(dir, dockerfile)); ok {
		return port, true
	}
	return packageJSONPort(filepath.Join(dir, packageJSON))
}

func dockerfilePort(file string) (int, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, false
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		if port, ok := matchPort(exposePattern, lines.Text()); ok {
			return port, true
		}
	}
	return 0, false
}

func packageJSONPort(file string) (int, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return 0, false
	}
	names := make([]string, 0, len(pkg.Scripts))
	for name := range pkg.Scripts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == startScript) != (names[j] == startScript) {
			return names[i] == startScript
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		if port, ok := matchPort(portPattern, pkg.Scripts[name]); ok {
			return port, true
		}
	}
	return 0, false
}

func matchPort(pattern *regexp.Regexp, s string) (int, bool) {
	m := pattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	port, err := strconv.Atoi(m[1])
	return port, err == nil && ValidPort(port)
}

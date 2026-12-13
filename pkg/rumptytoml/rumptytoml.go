// Package rumptytoml parses and validates rumpty.toml, the per-repository
// deploy configuration file.
package rumptytoml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// FileName is the name of the config file at the top of a repository.
const FileName = "rumpty.toml"

// Build methods accepted in [build] method.
const (
	MethodAuto       = "auto"
	MethodDockerfile = "dockerfile"
)

const (
	maxFileSize = 64 << 10
	maxEnvVars  = 200
	maxEnvValue = 32 << 10
	maxErrors   = 50
	maxKeys     = 1000
	maxNameLen  = 64
)

// Config is a parsed rumpty.toml. A nil pointer means the field is not in the file;
// Env is nil without an [env] table and non-nil, possibly empty, with one.
type Config struct {
	Root   *string
	Build  Build
	Run    Run
	Health Health
	Scale  Scale
	Env    map[string]string
}

// Build is the [build] table. Dockerfile is relative to Config.Root.
type Build struct {
	Method     *string
	Command    *string
	Dockerfile *string
}

// Run is the [run] table.
type Run struct {
	Command *string
	Port    *int
}

// Health is the [health] table.
type Health struct {
	Path *string
}

// Scale is the [scale] table.
type Scale struct {
	MinInstances                 *int
	MaxInstances                 *int
	RequestsPerSecondPerInstance *int
	SleepWhenIdleMinutes         *int
}

var (
	topKeys    = []string{"root", "build", "run", "health", "scale", "env"}
	buildKeys  = []string{"method", "command", "dockerfile"}
	runKeys    = []string{"command", "port"}
	healthKeys = []string{"path"}
	scaleKeys  = []string{"min_instances", "max_instances", "requests_per_second_per_instance", "sleep_when_idle_minutes"}

	envNameRE         = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	publicPrefixes    = []string{"NEXT_PUBLIC_", "VITE_", "PUBLIC_", "EXPO_PUBLIC_", "NUXT_PUBLIC_", "GATSBY_", "REACT_APP_"}
	alwaysSecretWords = []string{"PASSWORD", "PASSWD", "SECRET", "PRIVATE_KEY", "CREDENTIALS"}
	secretSuffixes    = []string{"_KEY", "_KEY_ID", "_SECRET", "_TOKEN"}
	secretWords       = []string{"PASSWORD", "PASSWD", "PRIVATE_KEY", "CREDENTIALS", "API_KEY", "APIKEY", "ACCESS_KEY", "SECRET_KEY", "_SECRET_", "_TOKEN_"}
)

// Load reads and parses dir/rumpty.toml. It returns ErrNotFound when the file
// does not exist and refuses symlinks and other non-regular files.
func Load(dir string) (*Config, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	info, err := root.Lstat(FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	notRegular := Errors{{Message: "must be a regular file, not a symlink or directory"}}
	if !info.Mode().IsRegular() {
		return nil, notRegular
	}
	f, err := root.Open(FileName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, notRegular
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse parses and validates the contents of a rumpty.toml. On failure the
// error is an Errors value listing every problem found.
func Parse(data []byte) (*Config, error) {
	if len(data) > maxFileSize {
		return nil, Errors{{Message: "file is larger than 64 KiB"}}
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	pos, keys := indexPositions(data)
	if keys > maxKeys {
		return nil, Errors{{Message: fmt.Sprintf("file has too many keys (%d); at most %d are allowed", keys, maxKeys)}}
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		var de *toml.DecodeError
		if errors.As(err, &de) {
			line, col := de.Position()
			return nil, Errors{{Line: line, Column: col, Message: strings.TrimPrefix(de.Error(), "toml: ")}}
		}
		return nil, Errors{{Message: err.Error()}}
	}

	p := &parser{pos: pos}
	cfg := p.config(doc)
	if len(p.errs) > 0 {
		slices.SortStableFunc(p.errs, func(a, b *Error) int {
			if a.Line != b.Line {
				return a.Line - b.Line
			}
			return a.Column - b.Column
		})
		if n := len(p.errs) - maxErrors; n > 0 {
			p.errs = append(p.errs[:maxErrors], &Error{Message: fmt.Sprintf("and %d more errors", n)})
		}
		return nil, p.errs
	}
	return cfg, nil
}

type parser struct {
	pos  positions
	errs Errors
}

func (p *parser) failf(keyPath []string, format string, args ...any) {
	at := p.pos.at(keyPath...)
	p.errs = append(p.errs, &Error{Line: at.line, Column: at.column, Message: fmt.Sprintf(format, args...)})
}

func (p *parser) config(doc map[string]any) *Config {
	cfg := &Config{}
	for _, k := range sortedKeys(doc) {
		v := doc[k]
		switch k {
		case "root":
			cfg.Root = p.relPath([]string{k}, v)
		case "build":
			p.build(p.table(k, v), &cfg.Build)
		case "run":
			p.run(p.table(k, v), &cfg.Run)
		case "health":
			p.health(p.table(k, v), &cfg.Health)
		case "scale":
			p.scale(p.table(k, v), &cfg.Scale)
		case "env":
			if t := p.table(k, v); t != nil {
				cfg.Env = p.env(t)
			}
		default:
			p.unknown(nil, k, topKeys)
		}
	}
	return cfg
}

func (p *parser) build(t map[string]any, b *Build) {
	for _, k := range sortedKeys(t) {
		keyPath := []string{"build", k}
		switch k {
		case "method":
			b.Method = p.str(keyPath, t[k])
			if b.Method != nil && *b.Method != MethodAuto && *b.Method != MethodDockerfile {
				p.failf(keyPath, "build.method must be %q or %q", MethodAuto, MethodDockerfile)
				b.Method = nil
			}
		case "command":
			b.Command = p.str(keyPath, t[k])
		case "dockerfile":
			b.Dockerfile = p.relPath(keyPath, t[k])
		default:
			p.unknown([]string{"build"}, k, buildKeys)
		}
	}
	_, hasMethod := t["method"]
	if b.Dockerfile != nil && (!hasMethod || (b.Method != nil && *b.Method != MethodDockerfile)) {
		p.failf([]string{"build", "dockerfile"}, "build.dockerfile is only allowed with method = %q", MethodDockerfile)
	}
}

func (p *parser) run(t map[string]any, r *Run) {
	for _, k := range sortedKeys(t) {
		keyPath := []string{"run", k}
		switch k {
		case "command":
			r.Command = p.str(keyPath, t[k])
		case "port":
			r.Port = p.integer(keyPath, t[k], 1, 65535)
		default:
			p.unknown([]string{"run"}, k, runKeys)
		}
	}
}

func (p *parser) health(t map[string]any, h *Health) {
	for _, k := range sortedKeys(t) {
		keyPath := []string{"health", k}
		switch k {
		case "path":
			h.Path = p.str(keyPath, t[k])
			if h.Path == nil {
				continue
			}
			if !strings.HasPrefix(*h.Path, "/") || strings.HasPrefix(*h.Path, "//") {
				p.failf(keyPath, "health.path must start with a single /")
				h.Path = nil
			} else if strings.ContainsFunc(*h.Path, isSpaceOrControl) || strings.ContainsAny(*h.Path, `?#\`) {
				p.failf(keyPath, "health.path must not contain spaces, control characters, ?, # or \\")
				h.Path = nil
			}
		default:
			p.unknown([]string{"health"}, k, healthKeys)
		}
	}
}

func (p *parser) scale(t map[string]any, s *Scale) {
	for _, k := range sortedKeys(t) {
		keyPath := []string{"scale", k}
		switch k {
		case "min_instances":
			s.MinInstances = p.integer(keyPath, t[k], 1, 0)
		case "max_instances":
			s.MaxInstances = p.integer(keyPath, t[k], 1, 0)
		case "requests_per_second_per_instance":
			s.RequestsPerSecondPerInstance = p.integer(keyPath, t[k], 1, 10000)
		case "sleep_when_idle_minutes":
			s.SleepWhenIdleMinutes = p.integer(keyPath, t[k], 1, 1440)
		default:
			p.unknown([]string{"scale"}, k, scaleKeys)
		}
	}
	if s.MinInstances != nil && s.MaxInstances != nil && *s.MinInstances > *s.MaxInstances {
		p.failf([]string{"scale", "max_instances"}, "scale.max_instances must be at least min_instances (%d)", *s.MinInstances)
	}
	if s.SleepWhenIdleMinutes != nil && s.MinInstances != nil && *s.MinInstances > 1 {
		p.failf([]string{"scale", "min_instances"}, "min_instances can't be above 1 when sleep_when_idle_minutes is set; a sleeping app scales from 0")
	}
	_, hasMax := t["max_instances"]
	if s.RequestsPerSecondPerInstance != nil && (!hasMax || (s.MaxInstances != nil && *s.MaxInstances <= 1)) {
		p.failf([]string{"scale", "requests_per_second_per_instance"}, "requests_per_second_per_instance needs max_instances above 1; it only matters when the app can scale out")
	}
}

func (p *parser) env(t map[string]any) map[string]string {
	if len(t) > maxEnvVars {
		p.failf([]string{"env"}, "too many env vars (%d); at most %d are allowed", len(t), maxEnvVars)
	}
	out := make(map[string]string, len(t))
	for _, k := range sortedKeys(t) {
		keyPath := []string{"env", k}
		name := shorten(k)
		switch {
		case !envNameRE.MatchString(k):
			p.failf(keyPath, "env var name %q is not valid; use letters, digits and _, and don't start with a digit", name)
			continue
		case strings.HasPrefix(strings.ToUpper(k), "RUMPTY_"):
			p.failf(keyPath, "%s: names starting with RUMPTY_ are reserved", name)
			continue
		case isPublicName(k) && hasSecretWord(k):
			p.failf(keyPath, "%s looks like a secret; a public name would expose it in browser code, and rumpty.toml is committed to the repo", name)
			continue
		case !isPublicName(k) && looksSecret(k):
			p.failf(keyPath, "%s looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret", name)
			continue
		}
		s, ok := t[k].(string)
		if !ok {
			hint := "; quote the value"
			if _, isTable := t[k].(map[string]any); isTable {
				hint = ""
			}
			p.failf(keyPath, "env.%s must be a string, not %s%s", name, typeName(t[k]), hint)
			continue
		}
		if len(s) > maxEnvValue {
			p.failf(keyPath, "env.%s is longer than 32 KiB", name)
			continue
		}
		if strings.ContainsRune(s, 0) {
			p.failf(keyPath, "env.%s must not contain NUL characters", name)
			continue
		}
		out[k] = s
	}
	return out
}

func (p *parser) table(name string, v any) map[string]any {
	t, ok := v.(map[string]any)
	if !ok {
		p.failf([]string{name}, "%s must be a table, like [%s], not %s", name, name, typeName(v))
	}
	return t
}

func (p *parser) unknown(section []string, key string, known []string) {
	keyPath := append(slices.Clone(section), key)
	msg := fmt.Sprintf("unknown key %q", shorten(key))
	if len(section) > 0 {
		msg += fmt.Sprintf(" in [%s]", section[0])
	}
	if s := suggest(key, known); s != "" {
		msg += fmt.Sprintf("; did you mean %q?", s)
	} else if len(section) > 0 && slices.Contains(topKeys, key) {
		msg += "; move it above the first [section]"
	}
	p.failf(keyPath, "%s", msg)
}

func (p *parser) str(keyPath []string, v any) *string {
	name := strings.Join(keyPath, ".")
	s, ok := v.(string)
	if !ok {
		p.failf(keyPath, "%s must be a string, not %s", name, typeName(v))
		return nil
	}
	if strings.TrimSpace(s) == "" {
		p.failf(keyPath, "%s must not be empty; leave it out to keep the current setting", name)
		return nil
	}
	if strings.ContainsRune(s, 0) {
		p.failf(keyPath, "%s must not contain NUL characters", name)
		return nil
	}
	return &s
}

func (p *parser) integer(keyPath []string, v any, lo, hi int) *int {
	name := strings.Join(keyPath, ".")
	n, ok := v.(int64)
	if !ok {
		hint := ""
		if s, isStr := v.(string); isStr {
			if _, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				hint = "; remove the quotes"
			}
		}
		p.failf(keyPath, "%s must be an integer, not %s%s", name, typeName(v), hint)
		return nil
	}
	if hi == 0 && n < int64(lo) {
		p.failf(keyPath, "%s must be at least %d", name, lo)
		return nil
	}
	if hi == 0 && n > math.MaxInt32 {
		p.failf(keyPath, "%s is too large", name)
		return nil
	}
	if hi != 0 && (n < int64(lo) || n > int64(hi)) {
		p.failf(keyPath, "%s must be between %d and %d", name, lo, hi)
		return nil
	}
	i := int(n)
	return &i
}

func (p *parser) relPath(keyPath []string, v any) *string {
	s := p.str(keyPath, v)
	if s == nil {
		return nil
	}
	clean := path.Clean(*s)
	if strings.HasPrefix(*s, "/") || strings.ContainsRune(*s, '\\') ||
		(len(*s) >= 2 && (*s)[1] == ':') || clean != *s ||
		clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsFunc(*s, isSpaceOrControl) {
		p.failf(keyPath, "%s must be a clean relative path inside the repository, like \"apps/api\"", strings.Join(keyPath, "."))
		return nil
	}
	return s
}

func isSpaceOrControl(r rune) bool {
	return r <= ' ' || r == 0x7f
}

func isPublicName(name string) bool {
	upper := strings.ToUpper(name)
	if strings.Contains(upper, "PUBLISHABLE") || strings.HasSuffix(upper, "_PUBLIC_KEY") {
		return true
	}
	for _, p := range publicPrefixes {
		if strings.HasPrefix(upper, p) {
			return true
		}
	}
	return false
}

func hasSecretWord(name string) bool {
	upper := strings.ToUpper(name)
	for _, w := range alwaysSecretWords {
		if strings.Contains(upper, w) {
			return true
		}
	}
	return false
}

func looksSecret(name string) bool {
	upper := strings.ToUpper(name)
	padded := "_" + upper + "_"
	for _, s := range secretSuffixes {
		if strings.HasSuffix(upper, s) {
			return true
		}
	}
	for _, w := range secretWords {
		if strings.Contains(padded, w) {
			return true
		}
	}
	return false
}

func typeName(v any) string {
	switch v.(type) {
	case string:
		return "a string"
	case int64:
		return "an integer"
	case float64:
		return "a decimal number"
	case bool:
		return "a boolean"
	case []any:
		return "an array"
	case map[string]any:
		return "a table"
	case time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		return "a date or time"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func shorten(s string) string {
	if len(s) <= maxNameLen {
		return s
	}
	cut := maxNameLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func suggest(key string, known []string) string {
	best, bestDist := "", 3
	for _, k := range known {
		if len(key) > len(k)+2 || len(k) > len(key)+2 {
			continue
		}
		if d := distance(strings.ToLower(key), k); d < bestDist {
			best, bestDist = k, d
		}
	}
	return best
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

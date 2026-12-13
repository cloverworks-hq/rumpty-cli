package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

const (
	EnvAPIURL    = "RUMPTY_API_URL"
	EnvToken     = "RUMPTY_API_KEY"
	EnvWorkspace = "RUMPTY_WORKSPACE"
	EnvLogLevel  = "RUMPTY_LOG_LEVEL"
)

var (
	DefaultAPIURL = "https://api.rumptycloud.com"
)

const (
	WorkspaceFromFlag  = "flag"
	WorkspaceFromEnv   = "env"
	WorkspaceFromSaved = "saved"
)

type Config struct {
	APIURL    string
	Token     string
	Workspace string
	LogLevel  string
	Verbose   bool

	savedLoginURL     string
	savedUsername     string
	tokenFromLogin    bool
	keychainErr       error
	workspaceSource   string
	resolvedWorkspace string
}

// LogLevelValue returns the effective log level from --verbose, --log-level, or $RUMPTY_LOG_LEVEL.
func (c *Config) LogLevelValue() string {
	if c.Verbose {
		return "debug"
	}
	if v := strings.TrimSpace(c.LogLevel); v != "" {
		return v
	}
	return envOr(EnvLogLevel, "warn")
}

func (c *Config) Resolve() {
	creds, loadErr := credentials.Load()

	if strings.TrimSpace(c.APIURL) == "" {
		c.APIURL = envOr(EnvAPIURL, creds.APIURL)
	}
	if strings.TrimSpace(c.APIURL) == "" {
		c.APIURL = DefaultAPIURL
	}
	if strings.TrimSpace(c.Token) == "" {
		c.Token = strings.TrimSpace(os.Getenv(EnvToken))
	}
	if strings.TrimSpace(c.Token) == "" && strings.TrimSpace(creds.Token) != "" {
		// A saved login only authenticates against the API it was created for.
		if saved := SavedAPIURL(creds); SameAPIURL(c.APIURL, saved) {
			c.Token = creds.Token
			c.tokenFromLogin = true
		} else {
			c.savedLoginURL = saved
		}
	}
	if errors.Is(loadErr, credentials.ErrKeychainRead) && SameAPIURL(c.APIURL, SavedAPIURL(creds)) {
		c.keychainErr = loadErr
	}
	c.savedUsername = creds.Username
	c.resolveWorkspace()
}

func (c *Config) resolveWorkspace() {
	if c.workspaceSource == WorkspaceFromFlag {
		return
	}
	if c.workspaceSource != "" && c.Workspace == c.resolvedWorkspace {
		c.Workspace = ""
	}
	c.workspaceSource = ""
	if c.Workspace = strings.TrimSpace(c.Workspace); c.Workspace != "" {
		c.workspaceSource = WorkspaceFromFlag
		return
	}
	if c.Workspace = strings.TrimSpace(os.Getenv(EnvWorkspace)); c.Workspace != "" {
		c.workspaceSource = WorkspaceFromEnv
		c.resolvedWorkspace = c.Workspace
		return
	}
	if !c.tokenFromLogin {
		return
	}
	saved := credentials.LoadWorkspace()
	if saved.Workspace != "" && SameAPIURL(c.APIURL, saved.APIURL) && saved.Username == c.savedUsername {
		c.Workspace = saved.Workspace
		c.workspaceSource = WorkspaceFromSaved
		c.resolvedWorkspace = c.Workspace
	}
}

func (c *Config) WorkspaceSource() string {
	return c.workspaceSource
}

func (c *Config) SaveDefaultWorkspace(slug string) error {
	if !c.tokenFromLogin {
		return NewUsageError("a default workspace needs rumpty login; with an API key, set $%s instead", EnvWorkspace)
	}
	return credentials.SaveWorkspace(credentials.DefaultWorkspace{
		APIURL:    c.APIURL,
		Username:  c.savedUsername,
		Workspace: slug,
	})
}

// SavedAPIURL returns the API URL a saved login belongs to.
func SavedAPIURL(creds credentials.File) string {
	if u := strings.TrimSpace(creds.APIURL); u != "" {
		return u
	}
	return DefaultAPIURL
}

// SameAPIURL reports whether two API base URLs point at the same API.
func SameAPIURL(a, b string) bool {
	return normalizeAPIURL(a) == normalizeAPIURL(b)
}

func normalizeAPIURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String()
}

func (c *Config) missingToken() string {
	if c.savedLoginURL != "" {
		return fmt.Sprintf("$%s (your saved login is for %s, not %s)", EnvToken, c.savedLoginURL, c.APIURL)
	}
	return "rumpty login or $" + EnvToken
}

func (c *Config) keychainReadError() error {
	if c.keychainErr == nil || strings.TrimSpace(c.Token) != "" {
		return nil
	}
	return fmt.Errorf("%w; run rumpty login", c.keychainErr)
}

func (c *Config) ValidateForAuth() error {
	if err := c.keychainReadError(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Token) == "" {
		return fmt.Errorf("missing %s", c.missingToken())
	}
	return nil
}

func (c *Config) ValidateForSSH() error {
	if err := c.keychainReadError(); err != nil {
		return err
	}
	var missing []string
	if strings.TrimSpace(c.Token) == "" {
		missing = append(missing, c.missingToken())
	}
	if strings.TrimSpace(c.Workspace) == "" {
		missing = append(missing, "$"+EnvWorkspace+", --ws, or rumpty workspaces use <slug>")
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("missing %s", strings.Join(missing, ", "))
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type UsageError struct {
	Message string
}

func (e *UsageError) Error() string { return e.Message }

func NewUsageError(format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...)}
}

func IsUsageError(err error) bool {
	var u *UsageError
	return errors.As(err, &u)
}

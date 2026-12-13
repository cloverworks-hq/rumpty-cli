package rumptytoml_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

func ptr[T any](v T) *T { return &v }

const full = `root = "apps/api"

[build]
method     = "dockerfile"
command    = "npm run build"
dockerfile = "docker/Dockerfile"

[run]
command = "node dist/server.js"
port    = 8080

[health]
path = "/healthz"

[scale]
min_instances = 1
max_instances = 3
requests_per_second_per_instance = 100
sleep_when_idle_minutes = 10

[env]
NODE_ENV = "production"
EMPTY = ""
`

func TestParseFull(t *testing.T) {
	cfg, err := rumptytoml.Parse([]byte(full))
	require.NoError(t, err)
	assert.Equal(t, &rumptytoml.Config{
		Root: ptr("apps/api"),
		Build: rumptytoml.Build{
			Method:     ptr("dockerfile"),
			Command:    ptr("npm run build"),
			Dockerfile: ptr("docker/Dockerfile"),
		},
		Run:    rumptytoml.Run{Command: ptr("node dist/server.js"), Port: ptr(8080)},
		Health: rumptytoml.Health{Path: ptr("/healthz")},
		Scale: rumptytoml.Scale{
			MinInstances:                 ptr(1),
			MaxInstances:                 ptr(3),
			RequestsPerSecondPerInstance: ptr(100),
			SleepWhenIdleMinutes:         ptr(10),
		},
		Env: map[string]string{"NODE_ENV": "production", "EMPTY": ""},
	}, cfg)
}

func TestParseValidFields(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want rumptytoml.Config
	}{
		{"empty file", "", rumptytoml.Config{}},
		{"comments only", "# nothing here\n\n", rumptytoml.Config{}},
		{"root", `root = "apps/api"`, rumptytoml.Config{Root: ptr("apps/api")}},
		{"root dot", `root = "."`, rumptytoml.Config{Root: ptr(".")}},
		{"method auto", "[build]\nmethod = \"auto\"", rumptytoml.Config{Build: rumptytoml.Build{Method: ptr(rumptytoml.MethodAuto)}}},
		{"build command", "[build]\ncommand = \"make\"", rumptytoml.Config{Build: rumptytoml.Build{Command: ptr("make")}}},
		{"dockerfile", "[build]\nmethod = \"dockerfile\"\ndockerfile = \"Dockerfile\"", rumptytoml.Config{Build: rumptytoml.Build{Method: ptr("dockerfile"), Dockerfile: ptr("Dockerfile")}}},
		{"run command", "[run]\ncommand = \"./server\"", rumptytoml.Config{Run: rumptytoml.Run{Command: ptr("./server")}}},
		{"port min", "[run]\nport = 1", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(1)}}},
		{"port max", "[run]\nport = 65535", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(65535)}}},
		{"health root", "[health]\npath = \"/\"", rumptytoml.Config{Health: rumptytoml.Health{Path: ptr("/")}}},
		{"min only", "[scale]\nmin_instances = 50", rumptytoml.Config{Scale: rumptytoml.Scale{MinInstances: ptr(50)}}},
		{"max only", "[scale]\nmax_instances = 1", rumptytoml.Config{Scale: rumptytoml.Scale{MaxInstances: ptr(1)}}},
		{"min equals max", "[scale]\nmin_instances = 4\nmax_instances = 4", rumptytoml.Config{Scale: rumptytoml.Scale{MinInstances: ptr(4), MaxInstances: ptr(4)}}},
		{"rps bounds", "[scale]\nmax_instances = 2\nrequests_per_second_per_instance = 10000", rumptytoml.Config{Scale: rumptytoml.Scale{MaxInstances: ptr(2), RequestsPerSecondPerInstance: ptr(10000)}}},
		{"sleep with min 1", "[scale]\nmin_instances = 1\nsleep_when_idle_minutes = 1440", rumptytoml.Config{Scale: rumptytoml.Scale{MinInstances: ptr(1), SleepWhenIdleMinutes: ptr(1440)}}},
		{"empty env table", "[env]", rumptytoml.Config{Env: map[string]string{}}},
		{"inline tables", "run = { port = 80 }\nenv = { A = \"1\" }", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(80)}, Env: map[string]string{"A": "1"}}},
		{"dotted keys", "run.port = 80", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(80)}}},
		{"env underscore and digits", "[env]\n_A1 = \"x\"\nPUBLIC_KEY_PATH = \"/k\"", rumptytoml.Config{Env: map[string]string{"_A1": "x", "PUBLIC_KEY_PATH": "/k"}}},
		{"utf-8 BOM", "\uFEFF[run]\nport = 80", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(80)}}},
		{"crlf", "[run]\r\nport = 80\r\n", rumptytoml.Config{Run: rumptytoml.Run{Port: ptr(80)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := rumptytoml.Parse([]byte(tt.in))
			require.NoError(t, err)
			assert.Equal(t, &tt.want, cfg)
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"syntax", "root = \n", `rumpty.toml:1: unexpected character U+000A at start of value`},
		{"duplicate key", "[run]\nport = 1\nport = 2", "rumpty.toml:3: "},
		{"root absolute", `root = "/srv/app"`, `rumpty.toml:1: root must be a clean relative path inside the repository, like "apps/api"`},
		{"root parent", "\nroot = \"../other\"", `rumpty.toml:2: root must be a clean relative path inside the repository, like "apps/api"`},
		{"root hidden parent", `root = "a/../../b"`, `rumpty.toml:1: root must be a clean relative path`},
		{"root unclean", `root = "./apps/api/"`, `rumpty.toml:1: root must be a clean relative path`},
		{"root backslash", `root = 'apps\api'`, `rumpty.toml:1: root must be a clean relative path`},
		{"root drive", `root = "C:/app"`, `rumpty.toml:1: root must be a clean relative path`},
		{"root empty", `root = ""`, `rumpty.toml:1: root must not be empty; leave it out to keep the current setting`},
		{"root type", `root = 1`, `rumpty.toml:1: root must be a string, not an integer`},
		{"method value", "[build]\nmethod = \"nixpacks\"", `rumpty.toml:2: build.method must be "auto" or "dockerfile"`},
		{"dockerfile without method", "[build]\ndockerfile = \"Dockerfile\"", `rumpty.toml:2: build.dockerfile is only allowed with method = "dockerfile"`},
		{"dockerfile with auto", "[build]\nmethod = \"auto\"\ndockerfile = \"Dockerfile\"", `rumpty.toml:3: build.dockerfile is only allowed with method = "dockerfile"`},
		{"dockerfile path", "[build]\nmethod = \"dockerfile\"\ndockerfile = \"../Dockerfile\"", `rumpty.toml:3: build.dockerfile must be a clean relative path`},
		{"command blank", "[run]\ncommand = \"  \"", `rumpty.toml:2: run.command must not be empty`},
		{"command NUL", "[run]\ncommand = \"a\\u0000b\"", `rumpty.toml:2: run.command must not contain NUL characters`},
		{"port string", "[run]\nport = \"80\"", `rumpty.toml:2: run.port must be an integer, not a string; remove the quotes`},
		{"port word", "[run]\nport = \"http\"", `rumpty.toml:2: run.port must be an integer, not a string`},
		{"port float", "[run]\nport = 80.5", `rumpty.toml:2: run.port must be an integer, not a decimal number`},
		{"port bool", "[run]\nport = true", `rumpty.toml:2: run.port must be an integer, not a boolean`},
		{"port array", "[run]\nport = [80]", `rumpty.toml:2: run.port must be an integer, not an array`},
		{"port zero", "[run]\nport = 0", `rumpty.toml:2: run.port must be between 1 and 65535`},
		{"port high", "[run]\nport = 65536", `rumpty.toml:2: run.port must be between 1 and 65535`},
		{"health no slash", "[health]\npath = \"healthz\"", `rumpty.toml:2: health.path must start with a single /`},
		{"health space", "[health]\npath = \"/a b\"", `rumpty.toml:2: health.path must not contain spaces, control characters, ?, # or \`},
		{"health query", "[health]\npath = \"/a?b=1\"", `rumpty.toml:2: health.path must not contain spaces`},
		{"health fragment", "[health]\npath = \"/a#b\"", `rumpty.toml:2: health.path must not contain spaces`},
		{"health backslash", "[health]\npath = '/a\\b'", `rumpty.toml:2: health.path must not contain spaces`},
		{"health other host", "[health]\npath = \"//evil.example/x\"", `rumpty.toml:2: health.path must start with a single /`},
		{"health date", "[health]\npath = 2024-01-01", `rumpty.toml:2: health.path must be a string, not a date or time`},
		{"min zero", "[scale]\nmin_instances = 0", `rumpty.toml:2: scale.min_instances must be at least 1`},
		{"min negative", "[scale]\nmin_instances = -1", `rumpty.toml:2: scale.min_instances must be at least 1`},
		{"max overflow", "[scale]\nmax_instances = 9223372036854775807", `rumpty.toml:2: scale.max_instances is too large`},
		{"max zero", "[scale]\nmax_instances = 0", `rumpty.toml:2: scale.max_instances must be at least 1`},
		{"rps zero", "[scale]\nmax_instances = 2\nrequests_per_second_per_instance = 0", `rumpty.toml:3: scale.requests_per_second_per_instance must be between 1 and 10000`},
		{"sleep high", "[scale]\nsleep_when_idle_minutes = 1441", `rumpty.toml:2: scale.sleep_when_idle_minutes must be between 1 and 1440`},
		{"min above max", "[scale]\nmin_instances = 3\nmax_instances = 2", `rumpty.toml:3: scale.max_instances must be at least min_instances (3)`},
		{"sleep with min above 1", "[scale]\nmin_instances = 2\nsleep_when_idle_minutes = 5", `rumpty.toml:2: min_instances can't be above 1 when sleep_when_idle_minutes is set; a sleeping app scales from 0`},
		{"rps without max", "[scale]\nrequests_per_second_per_instance = 50", `rumpty.toml:2: requests_per_second_per_instance needs max_instances above 1; it only matters when the app can scale out`},
		{"rps with max 1", "[scale]\nmax_instances = 1\nrequests_per_second_per_instance = 50", `rumpty.toml:3: requests_per_second_per_instance needs max_instances above 1`},
		{"section not table", `build = "auto"`, `rumpty.toml:1: build must be a table, like [build], not a string`},
		{"array of tables", "[[run]]\nport = 80", `rumpty.toml:1: run must be a table, like [run], not an array`},
		{"env not string", "[env]\nWORKERS = 4", `rumpty.toml:2: env.WORKERS must be a string, not an integer; quote the value`},
		{"env nested", "[env.sub]\nA = \"1\"", `rumpty.toml:1: env.sub must be a string, not a table`},
		{"env bad name", "[env]\n\"1ABC\" = \"x\"", `rumpty.toml:2: env var name "1ABC" is not valid`},
		{"env dash name", "[env]\nMY-VAR = \"x\"", `rumpty.toml:2: env var name "MY-VAR" is not valid`},
		{"env reserved", "[env]\nRUMPTY_APP = \"x\"", `rumpty.toml:2: RUMPTY_APP: names starting with RUMPTY_ are reserved`},
		{"env reserved lower", "[env]\nrumpty_app = \"x\"", `rumpty.toml:2: rumpty_app: names starting with RUMPTY_ are reserved`},
		{"env NUL", "[env]\nA = \"\\u0000\"", `rumpty.toml:2: env.A must not contain NUL characters`},
		{"env value too long", "[env]\nA = \"" + strings.Repeat("x", 32<<10+1) + "\"", `rumpty.toml:2: env.A is longer than 32 KiB`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := rumptytoml.Parse([]byte(tt.in))
			require.Error(t, err)
			assert.Nil(t, cfg)
			assert.True(t, strings.HasPrefix(err.Error(), tt.want), "got %q, want prefix %q", err.Error(), tt.want)
			assert.NotContains(t, err.Error(), "\n", "want exactly one error")
		})
	}
}

func TestParseEnvValueAtLimit(t *testing.T) {
	cfg, err := rumptytoml.Parse([]byte("[env]\nA = \"" + strings.Repeat("x", 32<<10) + "\""))
	require.NoError(t, err)
	assert.Len(t, cfg.Env["A"], 32<<10)
}

func TestParseSecretLookingEnv(t *testing.T) {
	tests := []struct {
		name   string
		secret bool
		public bool
	}{
		{"STRIPE_KEY", true, false},
		{"stripe_key", true, false},
		{"AWS_SECRET_ACCESS_KEY", true, false},
		{"AWS_ACCESS_KEY_ID", true, false},
		{"AWS_KEY_ID", true, false},
		{"GITHUB_TOKEN", true, false},
		{"APP_SECRET", true, false},
		{"SECRET", true, false},
		{"TOKEN", true, false},
		{"SECRET_KEY_BASE", true, false},
		{"DB_PASSWORD", true, false},
		{"MYPASSWORD", true, false},
		{"DB_PASSWD", true, false},
		{"SSH_PRIVATE_KEY_PEM", true, false},
		{"GOOGLE_CREDENTIALS_JSON", true, false},
		{"OPENAI_API_KEY_V2", true, false},
		{"APIKEY", true, false},
		{"MAPS_APIKEY", true, false},
		{"AUTH_TOKEN_V2", true, false},
		{"MY_SECRET_VALUE", true, false},
		{"NODE_ENV", false, false},
		{"LOG_LEVEL", false, false},
		{"CACHE_KEY_PREFIX", false, false},
		{"KEYBOARD", false, false},
		{"TOKENIZER", false, false},
		{"NEXT_PUBLIC_API_KEY", false, false},
		{"VITE_FIREBASE_API_KEY", false, false},
		{"PUBLIC_KEY_PATH", false, false},
		{"public_sentry_token", false, false},
		{"EXPO_PUBLIC_MAPS_KEY", false, false},
		{"NUXT_PUBLIC_API_KEY", false, false},
		{"GATSBY_ALGOLIA_SEARCH_KEY", false, false},
		{"REACT_APP_MAPBOX_TOKEN", false, false},
		{"STRIPE_PUBLISHABLE_KEY", false, false},
		{"CLERK_PUBLISHABLE_KEY_ID", false, false},
		{"JWT_PUBLIC_KEY", false, false},
		{"VITE_DB_PASSWORD", true, true},
		{"NEXT_PUBLIC_CLIENT_SECRET", true, true},
		{"REACT_APP_PASSWD", true, true},
		{"PUBLIC_PRIVATE_KEY_PEM", true, true},
		{"GATSBY_GOOGLE_CREDENTIALS", true, true},
		{"EXPO_PUBLIC_secret_value", true, true},
		{"STRIPE_PUBLISHABLE_SECRET", true, true},
		{"JWT_PASSWORD_PUBLIC_KEY", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rumptytoml.Parse([]byte("[env]\n" + tt.name + " = \"x\""))
			if !tt.secret {
				require.NoError(t, err)
				return
			}
			want := " looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret"
			if tt.public {
				want = " looks like a secret; a public name would expose it in browser code, and rumpty.toml is committed to the repo"
			}
			require.EqualError(t, err, "rumpty.toml:2: "+tt.name+want)
		})
	}
}

func TestParseUnknownKeys(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"[biuld]", `rumpty.toml:1: unknown key "biuld"; did you mean "build"?`},
		{"rot = \"a\"", `rumpty.toml:1: unknown key "rot"; did you mean "root"?`},
		{"plan = \"pro\"", `rumpty.toml:1: unknown key "plan"`},
		{"[volumes]", `rumpty.toml:1: unknown key "volumes"`},
		{"[build]\nmethd = \"auto\"", `rumpty.toml:2: unknown key "methd" in [build]; did you mean "method"?`},
		{"[build]\ncmd = \"x\"", `rumpty.toml:2: unknown key "cmd" in [build]`},
		{"[run]\nPort = 80", `rumpty.toml:2: unknown key "Port" in [run]; did you mean "port"?`},
		{"[health]\npaht = \"/\"", `rumpty.toml:2: unknown key "paht" in [health]; did you mean "path"?`},
		{"[scale]\nmin = 1", `rumpty.toml:2: unknown key "min" in [scale]`},
		{"[scale]\nmax_instance = 2", `rumpty.toml:2: unknown key "max_instance" in [scale]; did you mean "max_instances"?`},
		{"[run]\nport = 80\n\n[run.extra]\na = 1", `rumpty.toml:4: unknown key "extra" in [run]`},
		{"run = { prot = 80 }", `rumpty.toml:1: unknown key "prot" in [run]; did you mean "port"?`},
		{"[run]\n\"po rt\" = 80", `rumpty.toml:2: unknown key "po rt" in [run]; did you mean "port"?`},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			_, err := rumptytoml.Parse([]byte(tt.in))
			require.Error(t, err)
			assert.Equal(t, tt.want, err.Error())
		})
	}
}

func TestParseReportsAllErrorsSortedByLine(t *testing.T) {
	in := `[scale]
min_instances = 3
max_instances = 2

[run]
port = "80"

[env]
NODE_ENV = 1
API_KEY = "x"

[build]
methd = "auto"

root = "/abs"
`
	_, err := rumptytoml.Parse([]byte(in))
	require.Error(t, err)
	assert.Equal(t, strings.Join([]string{
		`rumpty.toml:3: scale.max_instances must be at least min_instances (3)`,
		`rumpty.toml:6: run.port must be an integer, not a string; remove the quotes`,
		`rumpty.toml:9: env.NODE_ENV must be a string, not an integer; quote the value`,
		`rumpty.toml:10: API_KEY looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret`,
		`rumpty.toml:13: unknown key "methd" in [build]; did you mean "method"?`,
		`rumpty.toml:15: unknown key "root" in [build]; move it above the first [section]`,
	}, "\n"), err.Error())

	var list rumptytoml.Errors
	require.ErrorAs(t, err, &list)
	require.Len(t, list, 6)
	assert.Equal(t, 13, list[4].Line)
	assert.Equal(t, 1, list[4].Column)

	var first *rumptytoml.Error
	require.ErrorAs(t, err, &first)
	assert.Equal(t, 3, first.Line)
}

func TestParseCapsErrorOutput(t *testing.T) {
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, "k%d = 1\n", i)
	}
	b.WriteString("[env]\n" + strings.Repeat("A", 1000) + "_TOKEN = \"x\"\n")
	_, err := rumptytoml.Parse([]byte(b.String()))
	var list rumptytoml.Errors
	require.ErrorAs(t, err, &list)
	require.Len(t, list, 51)
	assert.Equal(t, "rumpty.toml: and 11 more errors", list[50].Error())

	_, err = rumptytoml.Parse([]byte("[env]\n" + strings.Repeat("A", 1000) + "_TOKEN = \"x\"\n"))
	assert.EqualError(t, err, "rumpty.toml:2: "+strings.Repeat("A", 64)+"... looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret")
}

func TestParseHostileInputIsCheap(t *testing.T) {
	var many strings.Builder
	for i := 0; many.Len() < 60<<10; i++ {
		fmt.Fprintf(&many, "k%d=1\n", i)
	}
	inputs := map[string]string{
		"deep dotted key":    strings.Repeat("a.", 30000) + "a=1",
		"deep table header":  "[" + strings.Repeat("a.", 30000) + "a]",
		"many keys":          many.String(),
		"one very long key":  strings.Repeat("q", 65000) + "=1",
		"deep inline tables": strings.Repeat("a={", 5000) + strings.Repeat("}", 5000),
	}
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			require.LessOrEqual(t, len(in), 64<<10)
			start := time.Now()
			allocs := testing.AllocsPerRun(1, func() { _, _ = rumptytoml.Parse([]byte(in)) })
			assert.Less(t, time.Since(start), 2*time.Second)
			assert.Less(t, allocs, 1e6)
		})
	}
}

func TestParseTooManyKeys(t *testing.T) {
	var b strings.Builder
	b.WriteString("[env]\n")
	for i := range 1000 {
		fmt.Fprintf(&b, "V%d = \"x\"\n", i)
	}
	_, err := rumptytoml.Parse([]byte(b.String()))
	require.EqualError(t, err, "rumpty.toml: file has too many keys (1001); at most 1000 are allowed")

	inline := make([]string, 1000)
	for i := range inline {
		inline[i] = fmt.Sprintf("k%d = 1", i)
	}
	_, err = rumptytoml.Parse([]byte("x = { " + strings.Join(inline, ", ") + " }"))
	assert.EqualError(t, err, "rumpty.toml: file has too many keys (1001); at most 1000 are allowed")
}

func TestParseTooManyEnvVars(t *testing.T) {
	var b strings.Builder
	b.WriteString("[env]\n")
	for i := range 201 {
		fmt.Fprintf(&b, "V%d = \"x\"\n", i)
	}
	_, err := rumptytoml.Parse([]byte(b.String()))
	require.Error(t, err)
	assert.Equal(t, "rumpty.toml:1: too many env vars (201); at most 200 are allowed", err.Error())
}

func TestParseFileSize(t *testing.T) {
	limit := "#" + strings.Repeat("x", 64<<10-1)
	_, err := rumptytoml.Parse([]byte(limit))
	require.NoError(t, err)

	_, err = rumptytoml.Parse([]byte(limit + "x"))
	require.Error(t, err)
	assert.Equal(t, "rumpty.toml: file is larger than 64 KiB", err.Error())
}

func TestLoad(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		cfg, err := rumptytoml.Load(t.TempDir())
		require.ErrorIs(t, err, rumptytoml.ErrNotFound)
		assert.Nil(t, cfg)
	})
	t.Run("present", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, rumptytoml.FileName), []byte("[run]\nport = 3000\n"), 0o600))
		cfg, err := rumptytoml.Load(dir)
		require.NoError(t, err)
		assert.Equal(t, ptr(3000), cfg.Run.Port)
	})
	t.Run("empty", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, rumptytoml.FileName), nil, 0o600))
		cfg, err := rumptytoml.Load(dir)
		require.NoError(t, err)
		assert.Equal(t, &rumptytoml.Config{}, cfg)
	})
	t.Run("invalid", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, rumptytoml.FileName), []byte("[run]\nport = 0\n"), 0o600))
		_, err := rumptytoml.Load(dir)
		assert.EqualError(t, err, "rumpty.toml:2: run.port must be between 1 and 65535")
	})
	t.Run("too large", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, rumptytoml.FileName), make([]byte, 1<<20), 0o600))
		_, err := rumptytoml.Load(dir)
		assert.EqualError(t, err, "rumpty.toml: file is larger than 64 KiB")
	})
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, rumptytoml.FileName), 0o700))
		_, err := rumptytoml.Load(dir)
		assert.EqualError(t, err, "rumpty.toml: must be a regular file, not a symlink or directory")
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "other.toml")
		require.NoError(t, os.WriteFile(target, []byte("[run]\nport = 80\n"), 0o600))
		if err := os.Symlink(target, filepath.Join(dir, rumptytoml.FileName)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := rumptytoml.Load(dir)
		assert.EqualError(t, err, "rumpty.toml: must be a regular file, not a symlink or directory")
	})
	t.Run("missing dir", func(t *testing.T) {
		_, err := rumptytoml.Load(filepath.Join(t.TempDir(), "nope"))
		require.Error(t, err)
		assert.NotErrorIs(t, err, rumptytoml.ErrNotFound)
	})
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(full))
	f.Add([]byte(""))
	f.Add([]byte("[run]\nport = \"80\"\n[env]\nA_KEY = 1"))
	f.Add([]byte("run = { port = 80, x = { y = 1 } }\n[[scale]]\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := rumptytoml.Parse(data)
		if (cfg == nil) == (err == nil) {
			t.Fatalf("want exactly one of config or error, got %v, %v", cfg, err)
		}
	})
}

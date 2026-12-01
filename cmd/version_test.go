package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/update"
	"github.com/cloverworks-hq/rumpty-cli/internal/version"
)

func fakeReleases(t *testing.T, status int, tag string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"tag_name":"` + tag + `"}`))
	}))
	t.Cleanup(srv.Close)
	prev := update.LatestReleaseURL
	update.LatestReleaseURL = srv.URL
	t.Cleanup(func() { update.LatestReleaseURL = prev })
	return srv, &hits
}

func runVersion(t *testing.T, current string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	isolateCreds(t)
	prevVersion, prevCommit := version.Version, version.Commit
	version.Version, version.Commit = current, "none"
	t.Cleanup(func() { version.Version, version.Commit = prevVersion, prevCommit })

	rt, _ := newRuntime(t, &config.Config{})
	var out, errOut bytes.Buffer
	rt.Streams.Out = &out
	rt.Streams.ErrOut = &errOut
	root := NewRoot(rt)
	root.SetArgs(append([]string{"version"}, args...))
	root.SetOut(&out)
	root.SetErr(&errOut)
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestVersion_withoutCheckDoesNotContactGitHub(t *testing.T) {
	_, hits := fakeReleases(t, http.StatusOK, "v0.2.0")

	out, errOut, err := runVersion(t, "0.1.0")

	require.NoError(t, err)
	assert.Equal(t, "rumpty 0.1.0\n", out)
	assert.Empty(t, errOut)
	assert.Equal(t, int32(0), hits.Load())
}

func TestVersionCheck_comparesWithLatestRelease(t *testing.T) {
	tests := []struct {
		name, current, latest, want string
	}{
		{"newer release", "0.1.0", "v0.2.0", "A new rumpty release is available: 0.1.0 → 0.2.0"},
		{"up to date", "0.2.0", "v0.2.0", "No newer release is available."},
		{"ahead of latest", "0.3.0", "v0.2.0", "No newer release is available."},
		{"dev build", "dev", "v0.2.0", "The latest release is 0.2.0. This dev build can't be compared with it."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, hits := fakeReleases(t, http.StatusOK, tt.latest)

			out, errOut, err := runVersion(t, tt.current, "--check")

			require.NoError(t, err)
			assert.Contains(t, out, "rumpty "+tt.current+"\n")
			assert.Contains(t, out, tt.want)
			assert.Empty(t, errOut)
			assert.Equal(t, int32(1), hits.Load())
		})
	}
}

func TestVersionCheck_runsWhenNotifierIsDisabled(t *testing.T) {
	t.Setenv(update.EnvDisable, "1")
	_, hits := fakeReleases(t, http.StatusOK, "v0.2.0")

	out, _, err := runVersion(t, "0.1.0", "--check")

	require.NoError(t, err)
	assert.Contains(t, out, "0.1.0 → 0.2.0")
	assert.Equal(t, int32(1), hits.Load())
}

func TestVersionCheck_serverErrorIsNotFatal(t *testing.T) {
	fakeReleases(t, http.StatusServiceUnavailable, "")

	out, errOut, err := runVersion(t, "0.1.0", "--check")

	require.NoError(t, err)
	assert.Equal(t, "rumpty 0.1.0\n", out)
	assert.Contains(t, errOut, "Could not check for a newer release")
	assert.Contains(t, errOut, "503 Service Unavailable")
}

func TestVersionCheck_networkErrorIsNotFatal(t *testing.T) {
	srv, _ := fakeReleases(t, http.StatusOK, "v0.2.0")
	srv.Close()

	out, errOut, err := runVersion(t, "0.1.0", "--check")

	require.NoError(t, err)
	assert.Equal(t, "rumpty 0.1.0\n", out)
	assert.Contains(t, errOut, "Could not check for a newer release")
}

func TestVersionJSON_printsVersionAndCommitWithoutContactingGitHub(t *testing.T) {
	_, hits := fakeReleases(t, http.StatusOK, "v0.2.0")

	out, errOut, err := runVersion(t, "0.1.0", "-o", "json")

	require.NoError(t, err)
	assert.JSONEq(t, `{"version": "0.1.0", "commit": "none"}`, out)
	assert.Empty(t, errOut)
	assert.Equal(t, int32(0), hits.Load())
}

func TestVersionCheckJSON_reportsLatestRelease(t *testing.T) {
	tests := []struct {
		name, current, latest, want string
	}{
		{"newer release", "0.1.0", "v0.2.0", `{"version": "0.1.0", "commit": "none", "latest": "0.2.0", "update_available": true}`},
		{"up to date", "0.2.0", "v0.2.0", `{"version": "0.2.0", "commit": "none", "latest": "0.2.0", "update_available": false}`},
		{"dev build", "dev", "v0.2.0", `{"version": "dev", "commit": "none", "latest": "0.2.0", "update_available": false}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, hits := fakeReleases(t, http.StatusOK, tt.latest)

			out, errOut, err := runVersion(t, tt.current, "--check", "--output", "json")

			require.NoError(t, err)
			assert.JSONEq(t, tt.want, out)
			assert.Empty(t, errOut)
			assert.Equal(t, int32(1), hits.Load())
		})
	}
}

func TestVersionCheckJSON_failedCheckIsAnErrorFieldNotAnExitCode(t *testing.T) {
	fakeReleases(t, http.StatusServiceUnavailable, "")

	out, errOut, err := runVersion(t, "0.1.0", "--check", "-o", "json")

	require.NoError(t, err)
	assert.Empty(t, errOut, "the failure is in the JSON, not on stderr")
	var info map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &info))
	assert.Equal(t, "0.1.0", info["version"])
	assert.Contains(t, info["error"], "could not check for a newer release")
	assert.Contains(t, info["error"], "503 Service Unavailable")
	assert.NotContains(t, info, "latest")
	assert.NotContains(t, info, "update_available")
}

func TestVersion_rejectsUnknownOutputFormat(t *testing.T) {
	_, _, err := runVersion(t, "0.1.0", "-o", "yaml")

	require.Error(t, err)
}

func TestVersion_rejectsArguments(t *testing.T) {
	_, _, err := runVersion(t, "0.1.0", "extra")

	require.Error(t, err)
}

func TestRunsVersionCmd(t *testing.T) {
	rt, _ := newRuntime(t, &config.Config{})
	root := NewRoot(rt)
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"version"}, true},
		{[]string{"version", "--check"}, true},
		{[]string{"--verbose", "version", "--check"}, true},
		{[]string{"--ws", "acme", "version"}, true},
		{[]string{"vm", "ls"}, false},
		{[]string{"--ws", "version", "vm", "ls"}, false},
		{[]string{"--version"}, false},
		{nil, false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, runsVersionCmd(root, tt.args), "args %v", tt.args)
	}
}

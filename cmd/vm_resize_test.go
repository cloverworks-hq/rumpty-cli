package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestVMResizeHTTP(t *testing.T) {
	isolateCreds(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response string
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/vms":
			assert.Equal(t, "acme", r.Header.Get("X-Workspace-Slug"))
			response = `{"success":true,"data":[{"uid":"vm-1","slug":"web","kind":"persistent","status":"running","display_status":"running","plan_slug":"small","zone_slug":"lag-1","disk_gib":20}]}`
		case "GET /v1/plans":
			response = `{"success":true,"data":[
				{"slug":"small","kind":"persistent","zone_slug":"lag-1","vcpu":1,"memory_mib":2048,"included_disk_gib":20,"available":true},
				{"slug":"medium","kind":"persistent","zone_slug":"lag-1","vcpu":2,"memory_mib":4096,"included_disk_gib":40,"available":true}]}`
		case "POST /v1/vms/vm-1/resize":
			assert.Equal(t, "acme", r.Header.Get("X-Workspace-Slug"))
			assert.NotEmpty(t, r.Header.Get("X-Idempotency"))
			var body map[string]string
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "medium", body["plan_slug"])
			w.WriteHeader(http.StatusAccepted)
			response = `{"success":true,"data":{"operation_id":"op-1","vm_uid":"vm-1","action":"resize","status":"queued","vm_status":"provisioning"}}`
		case "GET /v1/operations/op-1":
			response = `{"success":true,"data":{"status":"succeeded"}}`
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)

	var out, progress bytes.Buffer
	rt := &app.Runtime{
		Config:  &config.Config{},
		Streams: term.Streams{Out: &out, ErrOut: &progress},
	}
	root := NewRoot(rt)
	root.SetArgs([]string{"--api-url", server.URL, "--token", "test-token", "--ws", "acme", "vm", "resize", "web", "--plan", "medium", "--yes"})
	require.NoError(t, root.Execute())
	assert.Contains(t, progress.String(), "Waiting for web to finish resizing")
	assert.Contains(t, out.String(), "Resized web to medium")
}

func TestVMResizeRequiresYesWithoutATerminal(t *testing.T) {
	isolateCreds(t)
	rt, _ := newRuntime(t, &config.Config{})
	root := NewRoot(rt)
	root.SetArgs([]string{"--token", "tok", "--ws", "acme", "vm", "resize", "web", "--plan", "medium"})
	require.ErrorContains(t, root.Execute(), "pass --yes")
}

func TestVMResizeArgs(t *testing.T) {
	isolateCreds(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"vm", "resize", "--plan", "medium"}, "missing VM name"},
		{[]string{"vm", "resize", "web", "--yes"}, "--plan is required"},
	} {
		rt, _ := newRuntime(t, &config.Config{})
		root := NewRoot(rt)
		root.SetArgs(append([]string{"--token", "tok", "--ws", "acme"}, tc.args...))
		err := root.Execute()
		require.ErrorContains(t, err, tc.want)
		assert.True(t, config.IsUsageError(err))
	}
}

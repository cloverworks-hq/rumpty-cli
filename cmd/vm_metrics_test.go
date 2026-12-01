package commands

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestVMMetrics_http(t *testing.T) {
	const available = `{"vm_uid":"vm-1","available":true,"stale":false,"sampled_at":"2026-12-01T10:00:00Z","cpu_percent":0,"memory_percent":41.2,"disk_percent":20.1,"network_rx_bytes":9007199254740993,"network_tx_bytes":0}`
	const network = `{"vm_uid":"vm-1","available":true,"stale":false,"sampled_at":"2026-12-01T10:00:00Z","network_rx_bytes":184549376,"network_tx_bytes":1536}`
	const smallNetwork = `{"vm_uid":"vm-1","available":true,"stale":false,"sampled_at":"2026-12-01T10:00:00Z","network_rx_bytes":500}`
	const stale = `{"vm_uid":"vm-1","available":true,"stale":true,"sampled_at":"2026-12-01T10:00:00Z","cpu_percent":0}`
	const unavailable = `{"vm_uid":"vm-1","available":false,"stale":false,"sampled_at":"2026-12-01T10:00:00Z","unavailable_reason":"no metrics received yet"}`
	for _, tc := range []struct {
		name    string
		payload string
		asJSON  bool
		want    []string
		omit    []string
	}{
		{
			name: "fresh", payload: available,
			want: []string{"web-1", "CPU", "0.0%", "Memory", "41.2%", "Root disk", "20.1%", "Network received", "8388608.0GiB", "Network sent", "0 B", "2026-12-01T10:00:00Z"},
			omit: []string{"stale"},
		},
		{name: "network units", payload: network, want: []string{"176MiB", "1.5KiB"}},
		{name: "small network counter", payload: smallNetwork, want: []string{"500 B"}},
		{name: "stale and partial", payload: stale, want: []string{"stale", "2026-12-01T10:00:00Z", "0.0%", "—"}, omit: []string{"0 B"}},
		{name: "unavailable", payload: unavailable, want: []string{"Metrics unavailable for web-1", "no metrics received yet"}, omit: []string{"Sampled at", "CPU"}},
		{name: "json with zeros", payload: available, asJSON: true},
		{name: "json without sample", payload: unavailable, asJSON: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateCreds(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "acme", r.Header.Get("X-Workspace-Slug"))
				switch r.URL.Path {
				case "/v1/vms":
					_, _ = io.WriteString(w, `{"success":true,"data":[{"uid":"vm-1","name":"Web One","slug":"web-1"}]}`)
				case "/v1/vms/vm-1/metrics/current":
					_, _ = io.WriteString(w, `{"success":true,"data":`+tc.payload+`}`)
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(server.Close)

			var out, progress bytes.Buffer
			rt := &app.Runtime{
				Config:  &config.Config{},
				Streams: term.Streams{Out: &out, ErrOut: &progress},
			}
			root := NewRoot(rt)
			args := []string{"--api-url", server.URL, "--token", "test-token", "vm", "metrics", "Web One", "--ws", "acme"}
			if tc.asJSON {
				args = append(args, "-o", "json")
			}
			root.SetArgs(args)
			require.NoError(t, root.Execute())
			assert.Empty(t, progress.String())
			if tc.asJSON {
				assert.JSONEq(t, tc.payload, out.String())
				if tc.name == "json with zeros" {
					assert.Contains(t, out.String(), `"network_rx_bytes": 9007199254740993`)
				}
			}
			for _, want := range tc.want {
				assert.Contains(t, out.String(), want)
			}
			for _, omit := range tc.omit {
				assert.NotContains(t, out.String(), omit)
			}
		})
	}
}

func TestVMMetrics_usageErrors(t *testing.T) {
	for want, args := range map[string][]string{
		"missing VM name":       {},
		"--ws":                  {"web-1"},
		"unknown output format": {"web-1", "--ws", "acme", "-o", "yaml"},
	} {
		t.Run(want, func(t *testing.T) {
			isolateCreds(t)
			rt, _ := newRuntime(t, &config.Config{})
			root := NewRoot(rt)
			root.SetArgs(append([]string{"--token", "tok", "vm", "metrics"}, args...))
			err := root.Execute()
			require.ErrorContains(t, err, want)
			assert.True(t, config.IsUsageError(err))
		})
	}
}

func TestVMMetrics_apiError(t *testing.T) {
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	gomock.InOrder(
		mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-1", Slug: "web-1"}}, nil),
		mock.EXPECT().GetVMCurrentMetrics(gomock.Any(), "acme", "vm-1").Return(api.VMCurrentMetrics{}, assert.AnError),
	)
	var out bytes.Buffer
	rt.Streams.Out = &out
	root := NewRoot(rt)
	root.SetArgs([]string{"--token", "tok", "vm", "metrics", "web-1", "--ws", "acme"})
	require.ErrorIs(t, root.Execute(), assert.AnError)
	assert.Empty(t, out.String())
}

package app_test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestRuntimeErrOut_usesTheErrorStream(t *testing.T) {
	var buf bytes.Buffer
	rt := &app.Runtime{Streams: term.Streams{ErrOut: &buf}}
	assert.Same(t, &buf, rt.ErrOut())
}

func TestRuntimeErrOut_fallsBackToStderr(t *testing.T) {
	rt := &app.Runtime{}
	assert.Same(t, os.Stderr, rt.ErrOut())
}

func TestRuntimeAPI_reusesConnectionsAcrossClients(t *testing.T) {
	var conns atomic.Int32
	var mu sync.Mutex
	var tokens []string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tokens = append(tokens, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"username":"ada"}}`))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)

	rt := &app.Runtime{Config: &config.Config{APIURL: srv.URL, Token: "first"}}
	ctx := context.Background()
	_, err := rt.API().Me(ctx)
	require.NoError(t, err)
	_, err = rt.API().Me(ctx)
	require.NoError(t, err)
	_, err = rt.APIWithToken(srv.URL, "second").Me(ctx)
	require.NoError(t, err)

	assert.Equal(t, int32(1), conns.Load())
	assert.Equal(t, []string{"Bearer first", "Bearer first", "Bearer second"}, tokens)
}

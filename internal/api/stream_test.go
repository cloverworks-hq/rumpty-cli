package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadEvents(t *testing.T) {
	body := ": comment\n" +
		"event: log\ndata: {\"uid\":\"a\",\"message\":\"one\"}\n\n" +
		"event: heartbeat\ndata: {}\n\n" +
		"event: log\ndata: line1\ndata: line2\n\n" +
		"event: tail\ndata: no blank line at the end"
	var got []streamEvent
	require.NoError(t, readEvents(strings.NewReader(body), func(ev streamEvent) error {
		got = append(got, ev)
		return nil
	}))
	require.Len(t, got, 3)
	assert.Equal(t, "log", got[0].Name)
	assert.JSONEq(t, `{"uid":"a","message":"one"}`, string(got[0].Data))
	assert.Equal(t, "line1\nline2", string(got[2].Data))
}

func TestReadEvents_crlfAndOversizedEvents(t *testing.T) {
	huge := strings.Repeat("x", maxEventSize+10)
	body := "event: log\r\ndata: {\"message\":\"before\"}\r\n\r\n" +
		"event: log\ndata: " + huge + "\n\n" +
		"event: log\ndata:{\"message\":\"after\"}\n\n"
	var got []string
	require.NoError(t, readEvents(strings.NewReader(body), func(ev streamEvent) error {
		got = append(got, string(ev.Data))
		return nil
	}))
	assert.Equal(t, []string{`{"message":"before"}`, `{"message":"after"}`}, got)
}

func TestStreamDeploymentAppLogs(t *testing.T) {
	var gotAuth, gotWorkspace, gotSession, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotWorkspace, gotPath = r.Header.Get("Authorization"), r.Header.Get(headerWorkspaceSlug), r.URL.Path
		gotSession = r.URL.Query().Get("session_id")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: session_id\ndata: {\"session_id\":\"s-2\"}\n\nevent: ready\ndata: {}\n\nevent: log\ndata: {\"message\":\"GET / 200\"}\n\n"))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok")
	var session string
	var lines []string
	err := c.StreamDeploymentAppLogs(context.Background(), "acme", "dep 1", "s-1", func(s string) { session = s }, func(l DeploymentLogLine) {
		lines = append(lines, l.Message)
	})
	require.NoError(t, err)
	assert.Equal(t, "Bearer tok", gotAuth)
	assert.Equal(t, "acme", gotWorkspace)
	assert.Equal(t, "s-1", gotSession)
	assert.Equal(t, "/v1/deployments/dep 1/logs/runtime/stream", gotPath)
	assert.Equal(t, "s-2", session)
	assert.Equal(t, []string{"GET / 200"}, lines)
}

func TestStreamDeploymentRunLogs_apiError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"success":false,"message":"deployment run not found"}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL, "tok").StreamDeploymentRunLogs(context.Background(), "acme", "d", "r", func(DeploymentLogLine) {})
	var apiErr *Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
	assert.Contains(t, err.Error(), "deployment run not found")
}

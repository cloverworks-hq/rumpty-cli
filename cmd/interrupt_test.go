//go:build unix

package commands

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func sendCtrlC() error {
	return syscall.Kill(os.Getpid(), syscall.SIGINT)
}

func requireInterrupted(t *testing.T, err error, want string) {
	t.Helper()
	var stopped *app.InterruptedError
	require.ErrorAs(t, err, &stopped)
	assert.Equal(t, 130, stopped.ExitCode())
	var msg bytes.Buffer
	stopped.Print(&msg)
	assert.Equal(t, want, msg.String())
}

func TestSnapshotCreate_ctrlCWhileWaiting(t *testing.T) {
	out, progress, err := runSnapshotCreate(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/vms":
			_, _ = io.WriteString(w, `{"success":true,"data":[{"uid":"vm-1","slug":"web"}]}`)
		case "POST /v1/vms/vm-1/snapshots":
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"success":true,"data":{"operation_id":"op-1","vm_uid":"vm-1","status":"queued"}}`)
		case "GET /v1/operations/op-1":
			assert.NoError(t, sendCtrlC())
			_, _ = io.WriteString(w, `{"success":true,"data":{"status":"running"}}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}, "web", "--name", "nightly")

	requireInterrupted(t, err, "Stopped waiting. Snapshot nightly is still being created.\nCheck with: rumpty vm snapshot ls web --ws acme\n")
	assert.Empty(t, out)
	assert.Contains(t, progress, "Waiting for snapshot nightly")
}

func TestDBCreate_ctrlCWhileWaiting(t *testing.T) {
	out, err := runDB(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.CreateDatabase(gomock.Any(), "ws-1", gomock.Any(), gomock.Any()).Return(api.DatabaseOperationResult{
			OperationID: "op-1",
			Status:      "queued",
			Database:    api.Database{UID: "db-1", Name: "prod-db", Status: "provisioning"},
		}, nil)
		m.GetOperation(gomock.Any(), "ws-1", "op-1").DoAndReturn(func(context.Context, string, string) (api.Operation, error) {
			assert.NoError(t, sendCtrlC())
			return api.Operation{Status: "running"}, nil
		}).MinTimes(1)
	}, "create", "prod-db", "--engine", "postgres", "--version", "16", "--plan", "seed", "--ws", "ws-1")

	requireInterrupted(t, err, "Stopped waiting. Database prod-db is still being created.\nCheck with: rumpty db info prod-db --ws ws-1\n")
	assert.NotContains(t, out, "Created database")
}

func TestDBCreate_failureIsNotReportedAsInterrupted(t *testing.T) {
	_, err := runDB(t, func(m *mocks.MockClientAPIMockRecorder) {
		m.CreateDatabase(gomock.Any(), "ws-1", gomock.Any(), gomock.Any()).Return(api.DatabaseOperationResult{
			OperationID: "op-1",
			Status:      "queued",
			Database:    api.Database{UID: "db-1", Name: "prod-db"},
		}, nil)
		m.GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "failed"}, nil)
	}, "create", "prod-db", "--engine", "postgres", "--version", "16", "--plan", "seed", "--ws", "ws-1")

	require.ErrorIs(t, err, api.ErrOperationFailed)
	var stopped *app.InterruptedError
	assert.NotErrorAs(t, err, &stopped)
}

const promptChildEnv = "RUMPTY_TEST_PROMPT_CHILD"

type ctrlCOnRead struct{}

func (ctrlCOnRead) Read([]byte) (int, error) {
	_ = sendCtrlC()
	time.Sleep(10 * time.Second)
	return 0, io.EOF
}

func TestLBDelete_ctrlCAtPromptAborts(t *testing.T) {
	if url := os.Getenv(promptChildEnv); url != "" {
		rt := &app.Runtime{
			Config:  &config.Config{},
			Streams: term.Streams{In: ctrlCOnRead{}, Out: os.Stdout, ErrOut: os.Stderr},
		}
		root := NewRoot(rt)
		root.SetArgs([]string{"--api-url", url, "--token", "tok", "--ws", "acme", "lb", "delete", "web"})
		_ = root.Execute()
		os.Exit(0)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "GET /v1/load-balancers" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"data":[{"uid":"lb-1","slug":"web","url":"https://web.example"}]}`)
	}))
	t.Cleanup(server.Close)

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLBDelete_ctrlCAtPromptAborts$") //nolint:gosec // re-runs this test binary
	cmd.Env = append(os.Environ(), promptChildEnv+"="+server.URL, "XDG_CONFIG_HOME="+t.TempDir())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()

	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	require.True(t, ok)
	assert.True(t, status.Signaled(), "the prompt should die from the signal; stderr: %s", stderr.String())
	assert.Equal(t, syscall.SIGINT, status.Signal())
	assert.Contains(t, stderr.String(), "Delete load balancer web")
	assert.NotContains(t, stderr.String(), "Stopped waiting")
}

func TestDeployDelete_ctrlCWhileWaiting(t *testing.T) {
	out, _, err := runDeploy(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil),
			m.DeleteDeployment(gomock.Any(), "acme", "dep-1", gomock.Any()).Return(api.DeploymentOperation{OperationID: "op-1", Status: "queued"}, nil),
			m.GetOperation(gomock.Any(), "acme", "op-1").DoAndReturn(func(context.Context, string, string) (api.Operation, error) {
				assert.NoError(t, sendCtrlC())
				return api.Operation{Status: "running"}, nil
			}).MinTimes(1),
		)
	}, "rm", "my-app", "--yes")

	requireInterrupted(t, err, "Stopped waiting. Deployment my-app is still being deleted.\nCheck with: rumpty ops get op-1 --ws acme\n")
	assert.Empty(t, out)
}

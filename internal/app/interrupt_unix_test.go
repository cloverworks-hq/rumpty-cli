//go:build unix

package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

var still = app.StillRunning{What: "Volume data is still being created", Check: "rumpty volume ls"}

func sendSignal(sig syscall.Signal) error {
	return syscall.Kill(os.Getpid(), sig)
}

func TestWait(t *testing.T) {
	errOther := errors.New("boom")
	for _, tc := range []struct {
		name       string
		workspace  string
		signal     syscall.Signal
		result     error
		wantCheck  string
		wantCode   int
		wantResult error
	}{
		{name: "ctrl-c", workspace: "acme", signal: syscall.SIGINT, result: context.Canceled, wantCheck: "rumpty volume ls --ws acme", wantCode: 130},
		{name: "sigterm without a workspace", signal: syscall.SIGTERM, result: context.Canceled, wantCheck: "rumpty volume ls", wantCode: 143},
		{name: "finished despite the signal", signal: syscall.SIGINT, result: nil},
		{name: "other error", result: errOther, wantResult: errOther},
		{name: "failed despite the signal", signal: syscall.SIGINT, result: errOther, wantResult: errOther},
		{name: "wrapped cancel", signal: syscall.SIGINT, result: fmt.Errorf("polling: %w", context.Canceled), wantCheck: "rumpty volume ls", wantCode: 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &app.Runtime{Config: &config.Config{Workspace: tc.workspace}}
			err := rt.Wait(context.Background(), nil, still, func(ctx context.Context) error {
				if tc.signal != 0 {
					require.NoError(t, sendSignal(tc.signal))
					select {
					case <-ctx.Done():
					case <-time.After(5 * time.Second):
						t.Error("the signal did not cancel the wait")
					}
				}
				return tc.result
			})
			if tc.wantCode == 0 {
				assert.Equal(t, tc.wantResult, err)
				return
			}
			var stopped *app.InterruptedError
			require.ErrorAs(t, err, &stopped)
			assert.Equal(t, tc.wantCheck, stopped.Check)
			assert.Equal(t, tc.wantCode, stopped.ExitCode())
		})
	}
}

func TestWait_parentCancelIsNotAnInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt := &app.Runtime{Config: &config.Config{}}
	err := rt.Wait(ctx, nil, still, func(ctx context.Context) error { return ctx.Err() })
	assert.Equal(t, context.Canceled, err)
}

const forceQuitChildEnv = "RUMPTY_TEST_FORCE_QUIT_CHILD"

func TestWait_secondCtrlCForceQuits(t *testing.T) {
	if os.Getenv(forceQuitChildEnv) != "" {
		rt := &app.Runtime{Config: &config.Config{}}
		_ = rt.Wait(context.Background(), nil, still, func(ctx context.Context) error {
			_ = sendSignal(syscall.SIGINT)
			<-ctx.Done()
			_ = sendSignal(syscall.SIGINT)
			time.Sleep(10 * time.Second)
			return ctx.Err()
		})
		os.Exit(0)
	}

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWait_secondCtrlCForceQuits$") //nolint:gosec // re-runs this test binary
	cmd.Env = append(os.Environ(), forceQuitChildEnv+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()

	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr, "stderr: %s", stderr.String())
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	require.True(t, ok)
	assert.True(t, status.Signaled())
	assert.Equal(t, syscall.SIGINT, status.Signal())
}

package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

type operationsFunc func(ctx context.Context, workspace, operationID string) (api.Operation, error)

func (f operationsFunc) GetOperation(ctx context.Context, workspace, operationID string) (api.Operation, error) {
	return f(ctx, workspace, operationID)
}

func statuses(t *testing.T, list ...api.OperationStatus) (operationsFunc, *int) {
	t.Helper()
	calls := 0
	return func(_ context.Context, workspace, operationID string) (api.Operation, error) {
		assert.Equal(t, "acme", workspace)
		assert.Equal(t, "op-1", operationID)
		status := list[min(calls, len(list)-1)]
		calls++
		return api.Operation{UID: "op-1", Status: status}, nil
	}, &calls
}

var fastWait = api.WaitOptions{Interval: time.Millisecond, Timeout: time.Second}

func TestOperationStatus(t *testing.T) {
	for _, tc := range []struct {
		status                    api.OperationStatus
		succeeded, failed, isDone bool
	}{
		{status: "succeeded", succeeded: true, isDone: true},
		{status: " Succeeded ", succeeded: true, isDone: true},
		{status: "FAILED\n", failed: true, isDone: true},
		{status: "running"},
		{status: ""},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			assert.Equal(t, tc.succeeded, tc.status.Succeeded())
			assert.Equal(t, tc.failed, tc.status.Failed())
			assert.Equal(t, tc.isDone, tc.status.Done())
		})
	}
	assert.Equal(t, api.OperationSucceeded, api.OperationStatus(" Succeeded ").Normalize())
}

func TestOperation_decodesStatusAsString(t *testing.T) {
	var op api.Operation
	require.NoError(t, json.Unmarshal([]byte(`{"uid":"op-1","status":" Succeeded "}`), &op))
	assert.Equal(t, api.OperationStatus(" Succeeded "), op.Status)

	out, err := json.Marshal(api.Operation{Status: api.OperationFailed})
	require.NoError(t, err)
	assert.Contains(t, string(out), `"status":"failed"`)
}

func TestWaitOperation_succeeded(t *testing.T) {
	client, calls := statuses(t, "queued", "running", " Succeeded ")

	op, err := api.WaitOperation(context.Background(), client, "acme", "op-1", fastWait)

	require.NoError(t, err)
	assert.Equal(t, 3, *calls)
	assert.Equal(t, api.OperationStatus(" Succeeded "), op.Status)
}

func TestWaitOperation_failed(t *testing.T) {
	client, calls := statuses(t, "running", "Failed")

	op, err := api.WaitOperation(context.Background(), client, "acme", "op-1", fastWait)

	require.ErrorIs(t, err, api.ErrOperationFailed)
	assert.Equal(t, 2, *calls)
	assert.Equal(t, "op-1", op.UID)
}

func TestWaitOperation_timeoutReturnsLastOperation(t *testing.T) {
	client, calls := statuses(t, "running")

	op, err := api.WaitOperation(context.Background(), client, "acme", "op-1", api.WaitOptions{Interval: time.Millisecond, Timeout: 200 * time.Millisecond})

	require.ErrorIs(t, err, api.ErrOperationTimeout)
	assert.Positive(t, *calls)
	assert.Equal(t, api.OperationStatus("running"), op.Status)
}

func TestWaitOperation_contextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := operationsFunc(func(context.Context, string, string) (api.Operation, error) {
		cancel()
		return api.Operation{Status: "running"}, nil
	})

	_, err := api.WaitOperation(ctx, client, "acme", "op-1", api.WaitOptions{Interval: time.Hour, Timeout: time.Hour})

	require.ErrorIs(t, err, context.Canceled)
}

func TestWaitOperation_cancelledBeforeFirstPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client, calls := statuses(t, "succeeded")

	_, err := api.WaitOperation(ctx, client, "acme", "op-1", fastWait)

	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, *calls)
}

func TestWaitOperation_returnsGetOperationError(t *testing.T) {
	boom := errors.New("boom")
	client := operationsFunc(func(context.Context, string, string) (api.Operation, error) {
		return api.Operation{}, boom
	})

	_, err := api.WaitOperation(context.Background(), client, "acme", "op-1", fastWait)

	require.ErrorIs(t, err, boom)
}

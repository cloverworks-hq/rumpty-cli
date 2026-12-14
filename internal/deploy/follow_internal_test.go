package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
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

func fastFollow(t *testing.T) {
	t.Helper()
	prev := []time.Duration{followPollInterval, reconnectDelay, maxReconnectDelay, finishDrain, appQuietHint}
	followPollInterval, reconnectDelay, maxReconnectDelay, finishDrain, appQuietHint = 10*time.Millisecond, time.Millisecond, 4*time.Millisecond, time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() {
		followPollInterval, reconnectDelay, maxReconnectDelay, finishDrain, appQuietHint = prev[0], prev[1], prev[2], prev[3], prev[4]
	})
}

func followRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer, *bytes.Buffer) {
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{Out: out, ErrOut: errOut},
		APIClient: mock,
	}, out, errOut
}

func line(uid, at, msg string) api.DeploymentLogLine {
	return api.DeploymentLogLine{UID: uid, OccurredAt: at, Step: "build", Stream: "progress", Message: msg}
}

func TestFollowRun_streamsUntilReadyWithoutDuplicates(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-1-abcdefgh", Status: "building"}}, nil)
	var connects atomic.Int32
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-1-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, onLine func(api.DeploymentLogLine)) error {
			// The saved copy (microseconds) and the live copy (nanoseconds,
			// new uid) of the same line, then a real repeat a second later.
			onLine(line("a", "2026-11-30T08:17:41.325104Z", "Build started."))
			onLine(line("b", "2026-11-30T08:17:41.325104355Z", "Build started."))
			onLine(line("c", "2026-11-30T08:17:42.000001Z", "Build started."))
			if connects.Add(1) == 1 {
				return errors.New("connection reset")
			}
			<-ctx.Done()
			return ctx.Err()
		}).MinTimes(2)
	var polls atomic.Int32
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-1-abcdefgh").DoAndReturn(
		func(context.Context, string, string, string) (api.DeploymentRun, error) {
			if polls.Add(1) < 4 {
				return api.DeploymentRun{UID: "run-1-abcdefgh", Status: "building"}, nil
			}
			return api.DeploymentRun{UID: "run-1-abcdefgh", Status: "ready"}, nil
		}).MinTimes(4)

	rt, out, errOut := followRuntime(mock)
	require.NoError(t, FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, false))
	assert.Equal(t, 2, strings.Count(out.String(), "Build started."), "the live copy is dropped; the real repeat stays")
	assert.Contains(t, errOut.String(), "reconnecting")
	assert.Contains(t, errOut.String(), "Run run-1-abcdefg is ready")
}

func TestFollowRun_failedRunReturnsError(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-2-abcdefgh", Status: "queued"}}, nil)
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-2-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, _ func(api.DeploymentLogLine)) error {
			<-ctx.Done()
			return ctx.Err()
		})
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-2-abcdefgh").Return(
		api.DeploymentRun{UID: "run-2-abcdefgh", Status: "failed", LastFailure: "npm ci exited 1"}, nil)

	rt, _, _ := followRuntime(mock)
	err := FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, false)
	require.EqualError(t, err, "run run-2-abcdefg failed: npm ci exited 1")
}

func TestFollowRun_finishedRunPrintsJSONLinesLikeALiveRun(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-3-abcdefgh", Status: "canceled"}}, nil)
	mock.EXPECT().ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-3-abcdefgh").Return([]api.DeploymentLogLine{
		{UID: "1", Message: "one", OccurredAt: "2026-11-30T08:00:00Z"}, {UID: "2", Message: "two", OccurredAt: "2026-11-30T08:00:01Z"},
	}, nil)

	rt, out, _ := followRuntime(mock)
	err := FollowRun(context.Background(), rt, "my-app", "", term.OutputJSON, false)
	require.EqualError(t, err, "run run-3-abcdefg canceled")
	jsonLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, jsonLines, 2, "one JSON object per line, as with a live run")
	assert.JSONEq(t, `{"uid":"1","run_uid":"","message":"one","occurred_at":"2026-11-30T08:00:00Z"}`, jsonLines[0])
	assert.JSONEq(t, `{"uid":"2","run_uid":"","message":"two","occurred_at":"2026-11-30T08:00:01Z"}`, jsonLines[1])
}

func TestFollowRun_stopsOnAuthErrorFromTheStream(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-4-abcdefgh", Status: "building"}}, nil)
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-4-abcdefgh", gomock.Any()).Return(&api.Error{StatusCode: 401, Message: "session expired"})
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-4-abcdefgh").Return(api.DeploymentRun{Status: "building"}, nil).AnyTimes()

	rt, _, _ := followRuntime(mock)
	done := make(chan error, 1)
	go func() { done <- FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, false) }()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "session expired")
	case <-time.After(2 * time.Second):
		t.Fatal("--follow kept running after a 401")
	}
}

func TestFollowRun_stopsOnAuthErrorFromThePoll(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-5-abcdefgh", Status: "building"}}, nil)
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-5-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, _ func(api.DeploymentLogLine)) error {
			<-ctx.Done()
			return ctx.Err()
		})
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-5-abcdefgh").Return(api.DeploymentRun{}, &api.Error{StatusCode: 404, Message: "deployment run not found"})

	rt, _, _ := followRuntime(mock)
	require.ErrorContains(t, FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, false), "deployment run not found")
}

func TestKeepStreaming_givesUpAfterRepeatedFailures(t *testing.T) {
	fastFollow(t)
	var calls int
	err := keepStreaming(context.Background(), io.Discard, io.Discard, newLinePrinter(io.Discard, term.OutputTable), func(context.Context) error {
		calls++
		return errors.New("502 bad gateway")
	})
	require.ErrorContains(t, err, "gave up after 5 reconnects: 502 bad gateway")
	assert.Equal(t, maxReconnects+1, calls)
}

func TestLinePrinter_forgetsOldKeys(t *testing.T) {
	p := newLinePrinter(io.Discard, term.OutputTable)
	for i := 0; i < seenLimit+10; i++ {
		p.print(api.DeploymentLogLine{UID: fmt.Sprint(i), Message: fmt.Sprint(i)})
	}
	assert.Len(t, p.seen, seenLimit)
	assert.Len(t, p.order, seenLimit)
}

func TestFollowApp_reconnectsWithSessionAndStopsOnCancel(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	var sessions []string
	mock.EXPECT().StreamDeploymentAppLogs(gomock.Any(), "acme", "dep-1", gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, session string, onSession func(string), onLine func(api.DeploymentLogLine)) error {
			sessions = append(sessions, session)
			onSession("s-1")
			onLine(api.DeploymentLogLine{Message: "GET / 200", OccurredAt: "2026-11-30T08:15:17.1Z"})
			if len(sessions) == 1 {
				return errors.New("EOF")
			}
			cancel()
			return ctx.Err()
		}).Times(2)

	rt, out, _ := followRuntime(mock)
	require.NoError(t, FollowApp(ctx, rt, "my-app", term.OutputJSON))
	assert.Equal(t, []string{"", "s-1"}, sessions, "the reconnect resumes the same session")
	assert.Equal(t, 1, strings.Count(out.String(), `"message":"GET / 200"`), "one JSON object per line, printed once")
}

func TestFollowApp_hintsWhenQuietAndStopsOnClientError(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().StreamDeploymentAppLogs(gomock.Any(), "acme", "dep-1", "", gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, string, string, string, func(string), func(api.DeploymentLogLine)) error {
			time.Sleep(60 * time.Millisecond)
			return &api.Error{StatusCode: 404, Message: "deployment not found"}
		})

	rt, _, errOut := followRuntime(mock)
	err := FollowApp(context.Background(), rt, "my-app", term.OutputTable)
	require.ErrorContains(t, err, "deployment not found")
	assert.Contains(t, errOut.String(), "scaled to zero")
	assert.NotContains(t, errOut.String(), "reconnecting")
}

func stdoutLine(uid, at, msg string) api.DeploymentLogLine {
	return api.DeploymentLogLine{UID: uid, OccurredAt: at, Step: "building", Stream: "stdout", Message: msg}
}

func stepLine(uid, at, step, stream, msg string) api.DeploymentLogLine {
	return api.DeploymentLogLine{UID: uid, OccurredAt: at, Step: step, Stream: stream, Message: msg}
}

func TestFollowRun_compactKeepsJSONLines(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-8-abcdefgh", Status: "ready"}}, nil)
	mock.EXPECT().ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-8-abcdefgh").Return([]api.DeploymentLogLine{
		stdoutLine("1", "2026-11-30T08:00:00Z", "$ buildctl build"),
	}, nil)

	rt, out, errOut := followRuntime(mock)
	require.NoError(t, FollowRun(context.Background(), rt, "my-app", "", term.OutputJSON, true))
	assert.JSONEq(t, `{"uid":"1","run_uid":"","step":"building","stream":"stdout","message":"$ buildctl build","occurred_at":"2026-11-30T08:00:00Z"}`, out.String())
	assert.NotContains(t, errOut.String(), "is ready in")
}

func TestIsBuildNoise(t *testing.T) {
	for msg, noise := range map[string]bool{
		"$ builder plan --out /workspace/x/plan.json":             true,
		"INFO Plan written to /workspace/x/plan.json":             true,
		"Fetching from storage.example/bucket/key":                true,
		"#6 sha256:abc 13.63MB / 235.31MB 2.1s":                   true,
		"#6 DONE 0.1s":                                            true,
		"Build plan written to /workspace/x/plan.json.":           true,
		"#12 0.512 npm ERR! missing script: build":                false,
		"#12 3.100 added 120 packages":                            false,
		"#12 ERROR: process did not complete successfully":        false,
		"error: cannot open /workspace/x/source/package.json":     false,
		"No start command could be found for /workspace/x/source": false,
		"INFO build failed in /workspace/x":                       false,
		"Detected service application type.":                      false,
		"Build timings: building 1m41s, total 1m44s.":             false,
	} {
		assert.Equal(t, noise, isBuildNoise(msg), msg)
	}
}

package deploy

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

func utcClock(t *testing.T) {
	t.Helper()
	prev := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = prev })
}

func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o750))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

func expectFollow(mock *mocks.MockClientAPI, run string) {
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: run, Status: "queued", CreatedAt: "2026-11-30T08:00:00Z"}}, nil)
}

func TestFollowRun_compactShowsStagesFromTheServersSteps(t *testing.T) {
	fastFollow(t)
	utcClock(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectFollow(mock, "run-6-abcdefgh")
	var connects atomic.Int32
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-6-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, onLine func(api.DeploymentLogLine)) error {
			onLine(stepLine("1", "2026-11-30T08:00:01Z", "queued", "progress", "Waiting for a machine to start the build."))
			onLine(stepLine("2", "2026-11-30T08:00:01Z", "preparing_build", "progress", "Preparing deployment build."))
			onLine(stepLine("3", "2026-11-30T08:00:02Z", "warming_cache", "progress", "Warming the build cache."))
			onLine(stepLine("4", "2026-11-30T08:00:04Z", "queued", "progress", "Build started."))
			onLine(stepLine("5", "2026-11-30T08:00:04Z", "cloning", "progress", "Preparing uploaded source."))
			onLine(stepLine("6", "2026-11-30T08:00:04Z", "cloning", "stdout", "Fetching from storage.example/bucket/key"))
			onLine(stepLine("7", "2026-11-30T08:00:06Z", "detecting", "progress", "Detecting application."))
			onLine(stepLine("8", "2026-11-30T08:00:08Z", "building", "progress", "Building image."))
			onLine(stepLine("9", "2026-11-30T08:00:09Z", "building", "stdout", "$ buildctl build --local context=/workspace/run/source"))
			onLine(stepLine("10", "2026-11-30T08:00:10Z", "building", "stdout", "#6 sha256:abc 13.63MB / 235.31MB 2.1s"))
			if connects.Add(1) == 1 {
				return errors.New("connection reset")
			}
			onLine(stepLine("11", "2026-11-30T08:01:40Z", "complete", "progress", "Build completed."))
			onLine(stepLine("12", "2026-11-30T08:01:40Z", "pushing", "progress", "Pushing image to registry."))
			onLine(stepLine("13", "2026-11-30T08:01:41Z", "checking_image", "progress", "Checking the image."))
			onLine(stepLine("14", "2026-11-30T08:01:42Z", "", "progress", "Something new from the server."))
			onLine(stepLine("15", "2026-11-30T08:01:43Z", "detecting", "progress", "Detecting application again."))
			<-ctx.Done()
			return ctx.Err()
		}).MinTimes(2)
	var polls atomic.Int32
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-6-abcdefgh").DoAndReturn(
		func(context.Context, string, string, string) (api.DeploymentRun, error) {
			if polls.Add(1) < 4 {
				return api.DeploymentRun{UID: "run-6-abcdefgh", Status: "building"}, nil
			}
			return api.DeploymentRun{UID: "run-6-abcdefgh", Status: "ready", CreatedAt: "2026-11-30T08:00:00Z", FinishedAt: "2026-11-30T08:01:56Z"}, nil
		}).MinTimes(4)

	rt, out, errOut := followRuntime(mock)
	require.NoError(t, FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, true))
	assert.Empty(t, out.String())
	assertGolden(t, "follow-success", errOut.String())
}

func failingRunLog() []api.DeploymentLogLine {
	saved := []api.DeploymentLogLine{
		stepLine("q", "2026-11-30T08:00:01Z", "queued", "progress", "Waiting for a machine to start the build."),
		stepLine("c", "2026-11-30T08:00:04Z", "cloning", "progress", "Preparing uploaded source."),
		stepLine("p", "2026-11-30T08:00:10Z", "building", "progress", "Building image."),
	}
	for i := range 50 {
		saved = append(saved,
			stdoutLine(fmt.Sprint(i), fmt.Sprintf("2026-11-30T08:00:%02dZ", 10+i), fmt.Sprintf("#9 %d.000 step output %d", i, i)),
			stdoutLine(fmt.Sprint("dup", i), fmt.Sprintf("2026-11-30T08:00:%02d.5Z", 10+i/2), fmt.Sprintf("#9 %d.000 step output %d", i, i)))
	}
	return append(saved,
		stdoutLine("noise", "2026-11-30T08:01:01Z", "#9 DONE 0.4s"),
		stdoutLine("err", "2026-11-30T08:01:02Z", `#9 ERROR: process "/bin/sh -c npm ci" did not complete successfully: exit code: 1`),
		stdoutLine("cmd", "2026-11-30T08:01:03Z", "$ buildctl build --local context=/workspace/run/source"))
}

func TestFollowRun_compactFailureShowsTheErrorTheEndOfTheLogAndNextSteps(t *testing.T) {
	fastFollow(t)
	utcClock(t)
	saved := failingRunLog()
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectFollow(mock, "run-7-abcdefgh")
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-7-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, onLine func(api.DeploymentLogLine)) error {
			for i := range saved[:20] {
				onLine(saved[i])
			}
			<-ctx.Done()
			return ctx.Err()
		})
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-7-abcdefgh").Return(
		api.DeploymentRun{UID: "run-7-abcdefgh", Status: "failed", LastFailure: "build failed", CreatedAt: "2026-11-30T08:00:00Z", FinishedAt: "2026-11-30T08:01:04Z"}, nil)
	mock.EXPECT().ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-7-abcdefgh").DoAndReturn(
		func(ctx context.Context, _, _, _ string) ([]api.DeploymentLogLine, error) {
			return saved, ctx.Err()
		})

	rt, out, errOut := followRuntime(mock)
	err := FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, true)
	require.EqualError(t, err, "run run-7-abcdefg failed: build failed", "the error still goes to the usual error line")
	assert.Empty(t, out.String())
	got := errOut.String()
	assert.Equal(t, 1, strings.Count(got, "step output 49\n"), "exact repeats are dropped")
	assert.NotContains(t, got, "step output 10\n", "only the last 40 lines are kept")
	assert.NotContains(t, got, "DONE")
	assert.NotContains(t, got, "buildctl")
	assertGolden(t, "follow-failure", got)
}

func TestFollowRun_compactCanceledRun(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListDeployments(gomock.Any(), "acme").Return([]api.Deployment{{UID: "dep-1", Slug: "my-app"}}, nil)
	mock.EXPECT().ListDeploymentRuns(gomock.Any(), "acme", "dep-1").Return([]api.DeploymentRun{{UID: "run-c-abcdefgh", Status: "canceled"}}, nil)
	mock.EXPECT().ListDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-c-abcdefgh").Return(nil, nil)

	rt, _, errOut := followRuntime(mock)
	err := FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, true)
	require.EqualError(t, err, "run run-c-abcdefg canceled")
	assert.Regexp(t, `\n  - Starting deploy +[\d.]+s\n\n  - Deployment canceled\n`, errOut.String())
}

func TestFollowRun_compactHintsAtTheFullLogWhenTheStreamGivesUp(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectFollow(mock, "run-9-abcdefgh")
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-9-abcdefgh", gomock.Any()).Return(errors.New("502 bad gateway")).Times(maxReconnects + 1)
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-9-abcdefgh").Return(api.DeploymentRun{Status: "building"}, nil).AnyTimes()

	rt, _, errOut := followRuntime(mock)
	err := FollowRun(context.Background(), rt, "my-app", "", term.OutputTable, true)
	require.ErrorContains(t, err, "gave up after 5 reconnects")
	assert.Regexp(t, `\n  - Starting deploy +lost the log stream +[\d.]+s\n`, errOut.String())
	assert.True(t, strings.HasSuffix(errOut.String(), "\n  Next steps\n    See the full log:  rumpty deploy logs my-app --run run-9-abcdefg --ws acme\n"), errOut.String())
}

func TestFollowRun_compactInterruptLeavesTheStageStopped(t *testing.T) {
	fastFollow(t)
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectFollow(mock, "run-i-abcdefgh")
	ctx, cancel := context.WithCancel(context.Background())
	mock.EXPECT().StreamDeploymentRunLogs(gomock.Any(), "acme", "dep-1", "run-i-abcdefgh", gomock.Any()).DoAndReturn(
		func(ctx context.Context, _, _, _ string, onLine func(api.DeploymentLogLine)) error {
			onLine(stepLine("1", "2026-11-30T08:00:04Z", "building", "progress", "Building image."))
			cancel()
			<-ctx.Done()
			return ctx.Err()
		})
	mock.EXPECT().GetDeploymentRun(gomock.Any(), "acme", "dep-1", "run-i-abcdefgh").Return(api.DeploymentRun{Status: "building"}, nil).AnyTimes()

	rt, _, errOut := followRuntime(mock)
	require.NoError(t, FollowRun(ctx, rt, "my-app", "", term.OutputTable, true))
	assert.Regexp(t, `\n  ✓ Starting deploy +run run-i-abcdefg +4\.0s\n`, errOut.String())
	assert.Regexp(t, `\n  - Building application +still running +[\d.]+s\n\n$`, errOut.String())
	assert.NotContains(t, errOut.String(), "Deployment successful")
}

func TestBuildProgress_unknownMessagesNeverMoveTheStage(t *testing.T) {
	var w bytes.Buffer
	b := newBuildProgress(term.NewTasks(&w, stepLabelWidth), "my-app", "")
	b.begin(&api.DeploymentRun{UID: "run-u-abcdefgh"})
	for _, l := range []api.DeploymentLogLine{
		stepLine("1", "2026-11-30T08:00:01Z", "teleporting", "progress", "Teleporting the source."),
		stepLine("2", "not a time", "", "progress", ""),
		stepLine("3", "", "mystery", "progress", "Doing something new."),
	} {
		b.add(&l)
	}
	b.close()
	assert.Equal(t, "  › Starting deploy\n"+
		"  › Starting deploy       Teleporting the source\n"+
		"  › Starting deploy       Doing something new\n"+
		"  - Starting deploy       Doing something new          0.0s\n", stripDurations(w.String()))
}

func TestBuildProgress_plainLogWithoutStepsShowsBuilding(t *testing.T) {
	var w bytes.Buffer
	b := newBuildProgress(term.NewTasks(&w, stepLabelWidth), "my-app", "")
	b.begin(&api.DeploymentRun{UID: "run-o-abcdefgh"})
	for _, l := range []api.DeploymentLogLine{
		{UID: "1", Message: "Step 1/3", OccurredAt: "2026-11-30T08:00:00Z"},
		{UID: "2", Message: "Step 2/3", OccurredAt: "2026-11-30T08:00:01Z"},
	} {
		b.add(&l)
	}
	require.NoError(t, b.finish(&api.DeploymentRun{UID: "run-o-abcdefgh", Status: "ready", FinishedAt: "2026-11-30T08:00:12Z"}))
	assert.Equal(t, "  › Starting deploy\n"+
		"  ✓ Starting deploy       run run-o-abcdefg            0.0s\n"+
		"  › Building application\n"+
		"  ✓ Building application                                12s\n"+
		"\n  ✓ Deployment successful\n", stripDurations(w.String()))
}

func TestBuildProgress_deployingStatusStartsTheApplication(t *testing.T) {
	var w bytes.Buffer
	b := newBuildProgress(term.NewTasks(&w, stepLabelWidth), "my-app", "")
	b.begin(&api.DeploymentRun{UID: "run-d-abcdefgh", Status: "building"})
	b.status(&api.DeploymentRun{Status: "deploying"})
	b.status(&api.DeploymentRun{Status: "building"})
	b.close()
	assert.Equal(t, "  › Starting deploy\n"+
		"  ✓ Starting deploy       run run-d-abcdefg            0.0s\n"+
		"  › Starting application\n"+
		"  - Starting application                               0.0s\n", stripDurations(w.String()))
}

var shortDuration = regexp.MustCompile(` \d\.\ds\n`)

func stripDurations(s string) string {
	return shortDuration.ReplaceAllString(s, " 0.0s\n")
}

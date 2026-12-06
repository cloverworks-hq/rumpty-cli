package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runBucket(t *testing.T, setup func(m *mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	root := NewRoot(rt)
	root.SetArgs(append([]string{"--token", "tok", "bucket"}, args...))
	root.SetOut(out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

var testBucket = api.AssetBucket{
	UID:              "01345acd",
	Name:             "dev assets",
	Slug:             "dev-assets",
	Status:           "ready",
	Visibility:       "public",
	StorageUsedBytes: 52428800,
	CreatedAt:        "2026-11-18T10:24:00Z",
}

func expectBuckets(m *mocks.MockClientAPIMockRecorder) {
	m.ListAssetBuckets(gomock.Any(), "ws-1").Return([]api.AssetBucket{testBucket}, nil)
}

func TestBucketLs_printsBuckets(t *testing.T) {
	out, err := runBucket(t, expectBuckets, "ls", "--ws", "ws-1")
	require.NoError(t, err)
	for _, want := range []string{"NAME", "STATUS", "dev-assets", "ready", "public", "50.0 MiB"} {
		assert.Contains(t, out, want)
	}
}

func TestBucketLs_json(t *testing.T) {
	out, err := runBucket(t, expectBuckets, "ls", "--ws", "ws-1", "-o", "json")
	require.NoError(t, err)
	assert.True(t, json.Valid([]byte(out)), out)
	assert.Contains(t, out, `"slug": "dev-assets"`)
}

func TestBucketLs_requiresWorkspace(t *testing.T) {
	out, err := runBucket(t, nil, "ls")
	require.ErrorContains(t, err, "--ws")
	assert.True(t, config.IsUsageError(err))
	assert.Empty(t, out)
}
func expectCreate(req api.CreateAssetBucketRequest) func(m *mocks.MockClientAPIMockRecorder) {
	return func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.CreateAssetBucket(gomock.Any(), "ws-1", req, gomock.Any()).
				Return(api.AssetBucketOperationResult{
					OperationID: "op-1",
					Status:      "queued",
					Bucket:      api.AssetBucket{UID: "b-1", Slug: req.Name},
				}, nil),
			m.GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
		)
	}
}
func TestBucketCreate_createsAndWaits(t *testing.T) {
	out, err := runBucket(t, expectCreate(api.CreateAssetBucketRequest{Name: "dev-assets", Visibility: "public"}),
		"create", "dev-assets", "--ws", "ws-1")
	require.NoError(t, err)
	assert.Contains(t, out, "Created bucket dev-assets")
	assert.NotContains(t, out, "Queued")
}

func expectDelete() func(m *mocks.MockClientAPIMockRecorder) {
	return func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListAssetBuckets(gomock.Any(), "ws-1").Return([]api.AssetBucket{testBucket}, nil),
			m.DeleteAssetBucket(gomock.Any(), "ws-1", testBucket.UID).Return(nil),
		)
	}
}
func TestBucketRm_deletesWithYes(t *testing.T) {
	out, err := runBucket(t, expectDelete(), "rm", "dev-assets", "--ws", "ws-1", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Deleted dev assets")
}

func TestBucketRm_requiresYesWhenNotInteractive(t *testing.T) {
	_, err := runBucket(t, expectBuckets, "rm", "dev-assets", "--ws", "ws-1")
	require.ErrorContains(t, err, "--yes")
}

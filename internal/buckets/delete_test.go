package buckets_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/buckets"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func exampleBucket() api.AssetBucket {
	return api.AssetBucket{
		UID:    "b-1",
		Slug:   "assets",
		Name:   "assets",
		Status: "ready",
	}
}

func newDeleteRuntime(t *testing.T, mock *mocks.MockClientAPI, in io.Reader) (*app.Runtime, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "prod-team"},
		Streams:   term.Streams{In: in, Out: out, ErrOut: out},
		APIClient: mock,
	}, out
}

func TestDelete_withYesDeletes(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	gomock.InOrder(
		mock.EXPECT().ListAssetBuckets(gomock.Any(), "prod-team").Return([]api.AssetBucket{exampleBucket()}, nil),
		mock.EXPECT().DeleteAssetBucket(gomock.Any(), "prod-team", "b-1").Return(nil),
	)
	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	require.NoError(t, buckets.Delete(context.Background(), rt, "assets", true))
	assert.Contains(t, out.String(), "Deleted assets")
}

func TestDelete_refusesWhenNotInteractive(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "prod-team").Return([]api.AssetBucket{exampleBucket()}, nil)
	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := buckets.Delete(context.Background(), rt, "assets", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--yes")
}

func TestDelete_notFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "prod-team").Return([]api.AssetBucket{}, nil)
	rt, _ := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := buckets.Delete(context.Background(), rt, "missing", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no bucket")
}

func TestDelete_deleteError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	gomock.InOrder(
		mock.EXPECT().ListAssetBuckets(gomock.Any(), "prod-team").Return([]api.AssetBucket{exampleBucket()}, nil),
		mock.EXPECT().DeleteAssetBucket(gomock.Any(), "prod-team", "b-1").Return(errors.New("failed")),
	)
	rt, out := newDeleteRuntime(t, mock, strings.NewReader(""))

	err := buckets.Delete(context.Background(), rt, "assets", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed")
	assert.NotContains(t, out.String(), "Deleted")
}

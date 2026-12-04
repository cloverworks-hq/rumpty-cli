package buckets_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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

func newRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "ws-1"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func TestList_printsBuckets(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "ws-1").Return([]api.AssetBucket{
		{Slug: "dev-assets", Status: "ready", Visibility: "public", StorageUsedBytes: 52428800},
		{Slug: "backups", Status: "provisioning", Visibility: "private"},
	}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, buckets.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	for _, want := range []string{
		"NAME", "STATUS", "VISIBILITY", "USED",
		"dev-assets", "ready", "public", "50.0 MiB",
		"backups", "provisioning", "private", "0 B",
	} {
		assert.Contains(t, s, want)
	}
}

func TestList_empty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "ws-1").Return([]api.AssetBucket{}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, buckets.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "No buckets in ws-1.")
	assert.NotContains(t, s, "NAME")
}

func TestList_json(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "ws-1").Return([]api.AssetBucket{
		{UID: "b-1", Slug: "assets", Status: "ready", StorageUsedBytes: 100},
	}, nil)

	rt, out := newRuntime(mock)

	require.NoError(t, buckets.List(context.Background(), rt, term.OutputJSON))
	var got []api.AssetBucket
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.Len(t, got, 1)
	assert.Equal(t, "assets", got[0].Slug)
	assert.Equal(t, int64(100), got[0].StorageUsedBytes)
}

func TestList_apiError(t *testing.T) {
	ctrl := gomock.NewController(t)
	unauthorized := errors.New("unauthorized")
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAssetBuckets(gomock.Any(), "ws-1").Return(nil, unauthorized)

	rt, out := newRuntime(mock)

	require.ErrorIs(t, buckets.List(context.Background(), rt, term.OutputTable), unauthorized)
	assert.Empty(t, out.String())
}

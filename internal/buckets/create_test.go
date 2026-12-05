package buckets_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/buckets"
)

func queued(slug, status string) api.AssetBucketOperationResult {
	return api.AssetBucketOperationResult{
		OperationID: "op-1",
		Status:      "queued",
		Bucket:      api.AssetBucket{UID: "b-1", Slug: slug, Status: status},
	}
}

func TestCreate_queuesBucket(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	req := api.CreateAssetBucketRequest{Name: "dev assets", Visibility: "private"}
	gomock.InOrder(
		mock.EXPECT().CreateAssetBucket(gomock.Any(), "ws-1", req, gomock.Any()).Return(queued("dev assets", "provisioning"), nil),
		mock.EXPECT().GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
	)
	rt, out := newRuntime(mock)

	require.NoError(t, buckets.Create(context.Background(), rt, "dev assets", "private"))
	assert.Contains(t, out.String(), "Created bucket dev assets")
}

func TestCreate_trimsNameAndVisibility(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	req := api.CreateAssetBucketRequest{Name: "dev assets", Visibility: "public"}
	gomock.InOrder(
		mock.EXPECT().CreateAssetBucket(gomock.Any(), "ws-1", req, gomock.Any()).Return(queued("dev assets", "provisioning"), nil),
		mock.EXPECT().GetOperation(gomock.Any(), "ws-1", "op-1").Return(api.Operation{Status: "succeeded"}, nil),
	)
	rt, out := newRuntime(mock)

	require.NoError(t, buckets.Create(context.Background(), rt, "  dev assets  ", " public "))
	assert.Contains(t, out.String(), "Created bucket dev assets")
}

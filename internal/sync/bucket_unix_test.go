//go:build unix

package sync

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestMintBucketKey_keepsTheKeyWhenInterrupted(t *testing.T) {
	for _, tc := range []struct {
		name      string
		operation func() (api.Operation, error)
		wantSaved bool
	}{
		{
			name: "ctrl-c while the key is being created",
			operation: func() (api.Operation, error) {
				require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGINT))
				return api.Operation{Status: "running"}, nil
			},
			wantSaved: true,
		},
		{
			name: "key creation failed",
			operation: func() (api.Operation, error) {
				return api.Operation{Status: api.OperationFailed}, nil
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().CreateAssetAccessKey(gomock.Any(), "acme", "bkt-1", gomock.Any()).Return(api.CreateAssetAccessKeyResult{
				AssetAccessKey:  api.AssetAccessKey{UID: "key-1", Name: "sync-key", AccessKeyID: "AK1", Endpoint: "https://s3.example.test"},
				SecretAccessKey: "test-secret",
				OperationID:     "op-1",
			}, nil)
			mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").DoAndReturn(
				func(context.Context, string, string) (api.Operation, error) { return tc.operation() },
			).MinTimes(1)
			rt := &app.Runtime{
				Config:    &config.Config{Token: "tok", Workspace: "acme"},
				Streams:   term.Streams{Out: io.Discard, ErrOut: io.Discard},
				APIClient: mock,
			}

			_, err := mintBucketKey(context.Background(), rt, "acme", &api.AssetBucket{UID: "bkt-1", Name: "photos", S3BucketName: "photos"})
			require.Error(t, err)

			var interrupted *app.InterruptedError
			assert.Equal(t, tc.wantSaved, errors.As(err, &interrupted))
			saved, ok := loadBucketKey("bkt-1")
			assert.Equal(t, tc.wantSaved, ok)
			if tc.wantSaved {
				assert.Equal(t, "AK1", saved.AccessKeyID)
			}
		})
	}
}

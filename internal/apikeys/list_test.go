package apikeys_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/apikeys"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func newListRuntime(mock *mocks.MockClientAPI) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func TestList_printsKeys(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{
		{
			Name:       "CI deploy",
			Prefix:     "3f9a1c2e",
			Scopes:     []string{"cli"},
			ExpiresAt:  "2027-02-16T10:24:00Z",
			CreatedAt:  "2026-11-18T10:24:00Z",
			LastUsedAt: "2026-11-19T11:02:13Z",
		},
		{
			Name:       "bot",
			Prefix:     "a1b2c3d4",
			Scopes:     []string{"cli"},
			ExpiresAt:  "2027-03-01T00:00:00Z",
			CreatedAt:  "2026-11-20T08:00:00Z",
			LastUsedAt: "2026-11-21T09:30:00Z",
		},
	}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	for _, want := range []string{
		"NAME", "PREFIX", "EXPIRES", "LAST USED", "CREATED",
		"CI deploy", "3f9a1c2e", "2027-02-16T10:24:00Z", "2026-11-18T10:24:00Z", "2026-11-19T11:02:13Z",
		"bot", "a1b2c3d4",
	} {
		assert.Contains(t, s, want)
	}
	assert.NotContains(t, s, "never")
}

func TestList_neverExpires(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{
		{
			Name:         "mcp",
			Prefix:       "9b8c7d6e",
			Scopes:       []string{"cli"},
			NeverExpires: true,
			CreatedAt:    "2026-11-30T13:19:05Z",
			LastUsedAt:   "2026-11-30T13:25:51Z",
		},
	}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "never")
	assert.Contains(t, s, "2026-11-30T13:19:05Z")
	assert.NotContains(t, s, "—")
}

func TestList_neverUsed(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{
		{
			Name:      "fresh",
			Prefix:    "c0ffee00",
			ExpiresAt: "2027-02-16T10:24:00Z",
			CreatedAt: "2026-11-18T10:24:00Z",
		},
	}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputTable))
	assert.Contains(t, out.String(), "never")
}

func TestList_unparseableDateShownAsIs(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{
		{Name: "odd", Prefix: "testing", ExpiresAt: "soon", CreatedAt: "2026-11-18T10:24:00Z"},
	}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputTable))
	assert.Contains(t, out.String(), "soon")
}

func TestList_empty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "No API keys.")
	assert.Contains(t, s, "rumpty api-key create")
	assert.NotContains(t, s, "NAME")
}

func TestList_json(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return([]api.APIKey{
		{
			UID:         "test-123",
			Name:        "CI deploy",
			Prefix:      "3f9a1c2e",
			Scopes:      []string{"cli"},
			Permissions: []string{"workspace.read"},
			ExpiresAt:   "2027-02-16T10:24:00Z",
			CreatedAt:   "2026-11-18T10:24:00Z",
		},
	}, nil)

	rt, out := newListRuntime(mock)

	require.NoError(t, apikeys.List(context.Background(), rt, term.OutputJSON))
	var got []api.APIKey
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.Len(t, got, 1)
	assert.Equal(t, "3f9a1c2e", got[0].Prefix)
	assert.Equal(t, "2027-02-16T10:24:00Z", got[0].ExpiresAt)
	assert.NotContains(t, out.String(), "API keys")
}

func TestList_apiError(t *testing.T) {
	ctrl := gomock.NewController(t)
	unauthorized := errors.New("unauthorized")
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListAPIKeys(gomock.Any()).Return(nil, unauthorized)

	rt, out := newListRuntime(mock)

	require.ErrorIs(t, apikeys.List(context.Background(), rt, term.OutputTable), unauthorized)
	assert.Empty(t, out.String())
}

package whoami_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/whoami"
)

func newRuntime(mock *mocks.MockClientAPI, workspace string) (*app.Runtime, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &app.Runtime{
		Config: &config.Config{
			Token:     "tok",
			Workspace: workspace,
			APIURL:    "https://api.rumptycloud.com",
		},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}, out
}

func TestShow_printsAccount(t *testing.T) {
	ctrl := gomock.NewController(t)

	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().Me(gomock.Any()).Return(api.User{Username: "cokerrd"}, nil)

	rt, out := newRuntime(mock, "dev-123")

	require.NoError(t, whoami.Show(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "cokerrd")
	assert.Contains(t, s, "https://api.rumptycloud.com")
	assert.Contains(t, s, "dev-123")
	assert.NotContains(t, s, "(none)")
}

func TestShow_noDefaultWorkspace(t *testing.T) {
	ctrl := gomock.NewController(t)

	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().Me(gomock.Any()).Return(api.User{Username: "cokerrd"}, nil)

	rt, out := newRuntime(mock, "")

	require.NoError(t, whoami.Show(context.Background(), rt, term.OutputTable))
	assert.Contains(t, out.String(), "(none)")
}

func TestShow_json(t *testing.T) {
	ctrl := gomock.NewController(t)

	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().Me(gomock.Any()).Return(api.User{Username: "cokerrd"}, nil)

	rt, out := newRuntime(mock, "dev-123")

	require.NoError(t, whoami.Show(context.Background(), rt, term.OutputJSON))
	var got whoami.Info
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, whoami.Info{
		Username:  "cokerrd",
		APIURL:    "https://api.rumptycloud.com",
		Workspace: "dev-123",
	}, got)
}

func TestShow_apiError(t *testing.T) {
	ctrl := gomock.NewController(t)

	unauthorized := errors.New("unauthorized")
	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().Me(gomock.Any()).Return(api.User{}, unauthorized)

	rt, _ := newRuntime(mock, "dev")

	require.ErrorIs(t, whoami.Show(context.Background(), rt, term.OutputTable), unauthorized)
}

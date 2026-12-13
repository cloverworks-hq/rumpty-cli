package workspace_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/workspace"
)

func TestList_printsWorkspaces(t *testing.T) {
	ctrl := gomock.NewController(t)

	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
		{Name: "Production", Slug: "production-team", IsDefault: true},
		{Name: "Dev", Slug: "acme-dev"},
	}, nil)

	out := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}

	require.NoError(t, workspace.List(context.Background(), rt, term.OutputTable))
	s := out.String()
	assert.Contains(t, s, "SLUG")
	assert.Contains(t, s, "NAME")
	assert.Contains(t, s, "production-team")
	assert.Contains(t, s, "acme-dev")
	assert.NotContains(t, s, "DEFAULT")
}

func TestList_marksCurrentWorkspace(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{
		{Name: "Production", Slug: "production-team"},
		{Name: "Dev", Slug: "acme-dev"},
	}, nil)

	out := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme-dev"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}

	require.NoError(t, workspace.List(context.Background(), rt, term.OutputTable))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 3)
	assert.True(t, strings.HasPrefix(lines[0], "SLUG"))
	assert.True(t, strings.HasSuffix(lines[0], "CURRENT"))
	assert.NotContains(t, lines[1], "*")
	assert.True(t, strings.HasSuffix(lines[2], "*"), lines[2])
	assert.Contains(t, lines[2], "acme-dev")
}

func TestList_empty(t *testing.T) {
	ctrl := gomock.NewController(t)

	mock := mocks.NewMockClientAPI(ctrl)
	mock.EXPECT().ListWorkspaces(gomock.Any()).Return([]api.Workspace{}, nil)

	out := &bytes.Buffer{}
	rt := &app.Runtime{
		Config:    &config.Config{Token: "tok"},
		Streams:   term.Streams{Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}

	require.NoError(t, workspace.List(context.Background(), rt, term.OutputTable))
	assert.Contains(t, strings.TrimSpace(out.String()), "No workspaces.")
}

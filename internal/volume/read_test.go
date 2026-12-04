package volume_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/volume"
)

// readRows splits output into whitespace-separated words per line and drops
// blank lines, so the tests do not depend on column padding.
func readRows(out string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			rows = append(rows, fields)
		}
	}
	return rows
}

func attachedVolume() api.Volume {
	return api.Volume{
		UID: "vol-2", Name: "pgdata", Slug: "pgdata", Description: "Postgres data", Status: "in-use",
		ZoneSlug: "olas-closet", SizeGiB: 50, Filesystem: "xfs", Formatted: true,
		VmUID: "vm-1", VmName: "web-1", DeviceName: "/dev/vdb", MountPath: "/mnt/rumpty/vol2",
		Usage:     &api.VolumeUsage{TotalBytes: 50 << 30, UsedBytes: 5 << 30, AvailableBytes: 45 << 30, UsedPercent: 10, SampledAt: "2026-11-18T11:29:30Z"},
		CreatedAt: "2026-11-18T10:40:00Z", AttachedAt: "2026-11-18T10:42:12Z",
	}
}

func TestList_printsTable(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume(), attachedVolume()}, nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.List(context.Background(), rt, term.OutputTable))

	assert.Equal(t, [][]string{
		{"NAME", "STATUS", "SIZE", "ZONE", "ATTACHED", "TO"},
		{"data", "available", "20", "GiB", "LOS1", "(Lagos)", "-"},
		{"pgdata", "in-use", "50", "GiB", "LOS1", "(Lagos)", "web-1"},
	}, readRows(out.String()))
}

func TestList_showsTheVMUIDWhenTheNameIsMissing(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	v := attachedVolume()
	v.VmName = ""
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{v}, nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.List(context.Background(), rt, term.OutputTable))

	assert.Contains(t, readRows(out.String()), []string{"pgdata", "in-use", "50", "GiB", "LOS1", "(Lagos)", "vm-1"})
}

func TestList_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	want := []api.Volume{attachedVolume()}
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return(want, nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.List(context.Background(), rt, term.OutputJSON))

	var got []api.Volume
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, want, got)
	assert.Contains(t, out.String(), `"zone_slug": "olas-closet"`, "JSON keeps the raw zone")
}

func TestList_emptyVolumes(t *testing.T) {
	tests := []struct {
		name   string
		format term.OutputFormat
		want   string
	}{
		{"table", term.OutputTable, "No volumes.\n"},
		{"json", term.OutputJSON, "[]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{}, nil)
			rt, out := newVolumeRuntime(t, mock)

			require.NoError(t, volume.List(context.Background(), rt, tt.format))

			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestList_returnsAPIError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	apiErr := &api.Error{StatusCode: 403, Message: "not allowed"}
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return(nil, apiErr)
	rt, out := newVolumeRuntime(t, mock)

	require.ErrorIs(t, volume.List(context.Background(), rt, term.OutputTable), apiErr)
	assert.Empty(t, out.String())
}

func TestGet_printsDetailsForAttachedVolume(t *testing.T) {
	for _, ref := range []string{"pgdata", "vol-2"} {
		t.Run(ref, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume(), attachedVolume()}, nil)
			mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-2").Return(attachedVolume(), nil)
			rt, out := newVolumeRuntime(t, mock)

			require.NoError(t, volume.Get(context.Background(), rt, ref, term.OutputTable))

			assert.Equal(t, [][]string{
				{"Name:", "pgdata"},
				{"Slug:", "pgdata"},
				{"UID:", "vol-2"},
				{"Description:", "Postgres", "data"},
				{"Status:", "in-use"},
				{"Zone:", "LOS1", "(Lagos)"},
				{"Size:", "50", "GiB"},
				{"Filesystem:", "xfs"},
				{"Formatted:", "yes"},
				{"Attached", "to:", "web-1"},
				{"Device:", "/dev/vdb"},
				{"Mount", "path:", "/mnt/rumpty/vol2"},
				{"Usage:", "5.0", "GiB", "of", "50.0", "GiB", "(10.0%)"},
				{"Created:", "2026-11-18T10:40:00Z"},
				{"Attached", "at:", "2026-11-18T10:42:12Z"},
				{"Detached", "at:", "-"},
			}, readRows(out.String()))
		})
	}
}

func TestGet_dashesBlankFieldsAndShowsFailureAndStaleUsage(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	failed := api.Volume{UID: "vol-1", Name: "data", Slug: "data", Status: "failed", LastFailure: "no space on host"}
	stale := attachedVolume()
	stale.Usage.Stale = true
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume()}, nil).Times(2)
	mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-1").Return(failed, nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.Get(context.Background(), rt, "data", term.OutputTable))

	rows := readRows(out.String())
	assert.Contains(t, rows, []string{"Description:", "-"})
	assert.Contains(t, rows, []string{"Attached", "to:", "-"})
	assert.Contains(t, rows, []string{"Usage:", "-"})
	assert.Contains(t, rows, []string{"Last", "failure:", "no", "space", "on", "host"})

	// Second call: a stale usage sample is flagged.
	mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-1").Return(stale, nil)
	rt2, out2 := newVolumeRuntime(t, mock)
	require.NoError(t, volume.Get(context.Background(), rt2, "data", term.OutputTable))
	assert.Contains(t, out2.String(), "(10.0%), stale")
}

func TestGet_hidesLastFailureWhenThereIsNone(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume()}, nil)
	mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-1").Return(testVolume(), nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.Get(context.Background(), rt, "data", term.OutputTable))

	assert.NotContains(t, out.String(), "Last failure")
}

func TestGet_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	want := attachedVolume()
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume(), want}, nil)
	mock.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-2").Return(want, nil)
	rt, out := newVolumeRuntime(t, mock)

	require.NoError(t, volume.Get(context.Background(), rt, "pgdata", term.OutputJSON))

	var got api.Volume
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, want, got)
}

func TestGet_unknownVolumeDoesNotFetchDetails(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume()}, nil)
	rt, out := newVolumeRuntime(t, mock)

	err := volume.Get(context.Background(), rt, "nope", term.OutputTable)

	require.ErrorContains(t, err, `no volume "nope"`)
	assert.Empty(t, out.String())
}

func TestGet_sharedNameAsksForTheUID(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	a, b := testVolume(), testVolume()
	b.UID = "vol-9"
	mock.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{a, b}, nil)
	rt, out := newVolumeRuntime(t, mock)

	err := volume.Get(context.Background(), rt, "data", term.OutputTable)

	require.ErrorContains(t, err, "multiple volumes match")
	assert.Empty(t, out.String())
}

func TestGet_returnsAPIErrors(t *testing.T) {
	apiErr := &api.Error{StatusCode: 500, Message: "boom"}
	tests := []struct {
		name   string
		expect func(*mocks.MockClientAPI)
	}{
		{"listing", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return(nil, apiErr)
		}},
		{"fetching", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListVolumes(gomock.Any(), "prod-team").Return([]api.Volume{testVolume()}, nil)
			m.EXPECT().GetVolume(gomock.Any(), "prod-team", "vol-1").Return(api.Volume{}, apiErr)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			tt.expect(mock)
			rt, out := newVolumeRuntime(t, mock)

			require.ErrorIs(t, volume.Get(context.Background(), rt, "data", term.OutputTable), apiErr)
			assert.Empty(t, out.String())
		})
	}
}

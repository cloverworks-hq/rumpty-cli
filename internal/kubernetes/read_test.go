package kubernetes_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/kubernetes"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const fakeSecret = "fake-secret-kubeconfig"

// clusterWithSecret is a cluster whose kubeconfig must never reach the output.
func clusterWithSecret() api.Cluster {
	c := testCluster()
	c.Endpoint = "https://k8s.example.com:6443"
	c.Kubeconfig = fakeSecret
	return c
}

func newReadMock(t *testing.T) *mocks.MockClientAPI {
	t.Helper()
	return mocks.NewMockClientAPI(gomock.NewController(t))
}

func tableRows(out string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		rows = append(rows, strings.Fields(line))
	}
	return rows
}

func TestList_printsTableWithoutKubeconfig(t *testing.T) {
	mock := newReadMock(t)
	second := api.Cluster{UID: "k8s-2", Name: "prod", Slug: "prod-1", Status: "running", DisplayStatus: "degraded", ZoneSlug: "zone-b", Version: "1.35.0"}
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{clusterWithSecret(), second}, nil)
	rt, out := newK8sRuntime(t, mock)

	require.NoError(t, kubernetes.List(context.Background(), rt, term.OutputTable))

	assert.Equal(t, [][]string{
		{"NAME", "SLUG", "STATUS", "VERSION", "ZONE"},
		{"staging", "staging", "running", "1.34.2", "LOS1", "(Lagos)"},
		{"prod", "prod-1", "degraded", "1.35.0", "zone-b"},
	}, tableRows(out.String()))
	assert.NotContains(t, out.String(), fakeSecret)
}

func TestList_jsonOmitsKubeconfig(t *testing.T) {
	mock := newReadMock(t)
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{clusterWithSecret()}, nil)
	rt, out := newK8sRuntime(t, mock)

	require.NoError(t, kubernetes.List(context.Background(), rt, term.OutputJSON))

	want := clusterWithSecret()
	want.Kubeconfig = ""
	var got []api.Cluster
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, []api.Cluster{want}, got)
	assert.NotContains(t, out.String(), fakeSecret)
	assert.NotContains(t, out.String(), `"kubeconfig"`)
}

func TestList_emptyClusters(t *testing.T) {
	tests := []struct {
		name   string
		format term.OutputFormat
		want   string
	}{
		{"table", term.OutputTable, "No clusters.\n"},
		{"json", term.OutputJSON, "[]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := newReadMock(t)
			mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{}, nil)
			rt, out := newK8sRuntime(t, mock)

			require.NoError(t, kubernetes.List(context.Background(), rt, tt.format))

			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestList_returnsAPIError(t *testing.T) {
	mock := newReadMock(t)
	apiErr := &api.Error{StatusCode: 403, Message: "not allowed"}
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return(nil, apiErr)
	rt, out := newK8sRuntime(t, mock)

	require.ErrorIs(t, kubernetes.List(context.Background(), rt, term.OutputTable), apiErr)
	assert.Empty(t, out.String())
}

func TestGet_findsClusterAndPrintsDetailsWithoutKubeconfig(t *testing.T) {
	for _, ref := range []string{"staging", "k8s-1"} {
		t.Run(ref, func(t *testing.T) {
			mock := newReadMock(t)
			mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{testCluster()}, nil)
			mock.EXPECT().GetCluster(gomock.Any(), "prod-team", "k8s-1").Return(clusterWithSecret(), nil)
			rt, out := newK8sRuntime(t, mock)

			require.NoError(t, kubernetes.Get(context.Background(), rt, ref, term.OutputTable))

			assert.Equal(t, [][]string{
				{"Name:", "staging"},
				{"Slug:", "staging"},
				{"UID:", "k8s-1"},
				{"Status:", "running"},
				{"Version:", "1.34.2"},
				{"Zone:", "LOS1", "(Lagos)"},
				{"Endpoint:", "https://k8s.example.com:6443"},
			}, tableRows(out.String()))
			assert.NotContains(t, out.String(), fakeSecret)
		})
	}
}

func TestGet_prefersDisplayStatusAndDashesBlankFields(t *testing.T) {
	mock := newReadMock(t)
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{testCluster()}, nil)
	mock.EXPECT().GetCluster(gomock.Any(), "prod-team", "k8s-1").Return(
		api.Cluster{UID: "k8s-1", Name: "staging", Slug: "staging", Status: "running", DisplayStatus: "degraded"}, nil)
	rt, out := newK8sRuntime(t, mock)

	require.NoError(t, kubernetes.Get(context.Background(), rt, "staging", term.OutputTable))

	rows := tableRows(out.String())
	assert.Contains(t, rows, []string{"Status:", "degraded"})
	assert.Contains(t, rows, []string{"Endpoint:", "-"})
}

func TestGet_jsonOmitsKubeconfig(t *testing.T) {
	mock := newReadMock(t)
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{testCluster()}, nil)
	mock.EXPECT().GetCluster(gomock.Any(), "prod-team", "k8s-1").Return(clusterWithSecret(), nil)
	rt, out := newK8sRuntime(t, mock)

	require.NoError(t, kubernetes.Get(context.Background(), rt, "staging", term.OutputJSON))

	want := clusterWithSecret()
	want.Kubeconfig = ""
	var got api.Cluster
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, want, got)
	assert.NotContains(t, out.String(), fakeSecret)
	assert.NotContains(t, out.String(), `"kubeconfig"`)
}

func TestGet_unknownClusterDoesNotFetchDetails(t *testing.T) {
	mock := newReadMock(t)
	mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{testCluster()}, nil)
	rt, out := newK8sRuntime(t, mock)

	err := kubernetes.Get(context.Background(), rt, "nope", term.OutputTable)

	require.ErrorContains(t, err, `no cluster "nope"`)
	assert.Empty(t, out.String())
}

func TestGet_returnsAPIErrors(t *testing.T) {
	apiErr := &api.Error{StatusCode: 500, Message: "boom"}
	tests := []struct {
		name   string
		expect func(*mocks.MockClientAPI)
	}{
		{"listing", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListClusters(gomock.Any(), "prod-team").Return(nil, apiErr)
		}},
		{"fetching", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListClusters(gomock.Any(), "prod-team").Return([]api.Cluster{testCluster()}, nil)
			m.EXPECT().GetCluster(gomock.Any(), "prod-team", "k8s-1").Return(api.Cluster{}, apiErr)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := newReadMock(t)
			tt.expect(mock)
			rt, out := newK8sRuntime(t, mock)

			require.ErrorIs(t, kubernetes.Get(context.Background(), rt, "staging", term.OutputTable), apiErr)
			assert.Empty(t, out.String())
		})
	}
}

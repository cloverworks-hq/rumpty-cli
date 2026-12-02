//go:build linux

package kubernetes_test

import (
	"context"
	"io"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"golang.org/x/sys/unix"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/kubernetes"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestList_interactiveStatusBadgesAndSummary(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm")
	pts, err := os.OpenRoot("/dev/pts")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pts.Close() })
	for _, tc := range []struct {
		name    string
		extra   []api.Cluster
		summary string
	}{
		{"one", nil, "1 cluster"},
		{"two", []api.Cluster{{Name: "prod", Status: "running", DisplayStatus: "degraded"}}, "2 clusters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
			require.NoError(t, err)
			t.Cleanup(func() { _ = master.Close() })
			fd := int(master.Fd()) //nolint:gosec // The terminal file descriptor fits in an int.
			number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
			require.NoError(t, err)
			require.NoError(t, unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0))
			slave, err := pts.OpenFile(strconv.Itoa(number), os.O_WRONLY|unix.O_NOCTTY, 0)
			require.NoError(t, err)
			t.Cleanup(func() { _ = slave.Close() })

			mock := newReadMock(t)
			clusters := append([]api.Cluster{clusterWithSecret()}, tc.extra...)
			mock.EXPECT().ListClusters(gomock.Any(), "prod-team").Return(clusters, nil)
			rt, _ := newK8sRuntime(t, mock)
			rt.Streams.Out = slave
			require.True(t, term.IsInteractive(slave))
			require.NoError(t, kubernetes.List(context.Background(), rt, term.OutputTable))
			require.NoError(t, slave.Close())
			out, err := io.ReadAll(master)
			if err != nil {
				require.ErrorIs(t, err, unix.EIO)
			}
			assert.Contains(t, string(out), "● running")
			if len(tc.extra) != 0 {
				assert.Contains(t, string(out), "◐ degraded")
			}
			assert.Contains(t, string(out), tc.summary+"\r\n")
			assert.NotContains(t, string(out), fakeSecret)
		})
	}
}

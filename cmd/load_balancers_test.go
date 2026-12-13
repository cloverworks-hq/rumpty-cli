package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
)

func runLB(t *testing.T, setup func(m *mocks.MockClientAPIMockRecorder), args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	rt, mock := newRuntime(t, &config.Config{})
	if setup != nil {
		setup(mock.EXPECT())
	}
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	root := NewRoot(rt)
	root.SetArgs(append([]string{"--token", "tok", "--ws", "acme"}, args...))
	root.SetOut(out)
	root.SetErr(out)
	err := root.Execute()
	return out.String(), err
}

func lbFixture() api.LoadBalancer {
	return api.LoadBalancer{UID: "lb-1", Slug: "web", Status: "ready"}
}

func TestLBUpdate_sendsOnlyChangedFlags(t *testing.T) {
	_, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		sticky := false
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{lbFixture()}, nil),
			m.UpdateLoadBalancer(gomock.Any(), "acme", "lb-1", &api.UpdateLoadBalancerRequest{
				StickySessions: &sticky,
				AllowedCIDRs:   &[]string{},
			}, gomock.Any()).Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(lbFixture(), nil),
		)
	}, "lb", "update", "web", "--sticky=false", "--allow-all")
	require.NoError(t, err)
}

func TestLBUpdate_usageErrors(t *testing.T) {
	cases := map[string][]string{
		"nothing to update":                                    {"lb", "update", "web"},
		"--vm needs at least one VM":                           {"lb", "update", "web", "--vm", ""},
		"--allow needs a CIDR":                                 {"lb", "update", "web", "--allow", " "},
		"choose one of round_robin, least_requests, source_ip": {"lb", "update", "web", "--algorithm", "foo"},
		"slow start must be between 0 (off) and 300":           {"lb", "update", "web", "--slow-start", "301"},
		"only work with round_robin":                           {"lb", "update", "web", "--sticky", "--algorithm", "least_requests"},
		"grpc load balancers use tcp": {
			"lb", "update", "web", "--protocol", "grpc", "--health-protocol", "http",
		},
	}
	for want, args := range cases {
		t.Run(want, func(t *testing.T) {
			_, err := runLB(t, nil, args...)
			require.Error(t, err)
			assert.True(t, config.IsUsageError(err), err)
			assert.Contains(t, err.Error(), want)
		})
	}
}

func TestLBCreate_usageErrors(t *testing.T) {
	cases := map[string][]string{
		"--vm is required":             {"load-balancer", "create", "web", "--port", "8080"},
		"--port is required":           {"lb", "create", "web", "--vm", "web-1"},
		"missing load balancer name":   {"lb", "create"},
		`invalid CIDR "1.2.3.4"`:       {"lb", "create", "web", "--vm", "web-1", "-p", "80", "--allow", "1.2.3.4"},
		"health check path must start": {"lb", "create", "web", "--vm", "web-1", "-p", "80", "--health-path", "x"},
		"--allow needs a CIDR":         {"lb", "create", "web", "--vm", "web-1", "-p", "80", "--allow", ""},
		`unknown algorithm "foo"`:      {"lb", "create", "web", "--vm", "web-1", "-p", "80", "--algorithm", "foo"},
		"round_robin and least_requests only": {
			"lb", "create", "web", "--vm", "web-1", "-p", "80", "--algorithm", "source_ip", "--slow-start", "10",
		},
	}
	for want, args := range cases {
		t.Run(want, func(t *testing.T) {
			_, err := runLB(t, nil, args...)
			require.Error(t, err)
			assert.True(t, config.IsUsageError(err), err)
			assert.Contains(t, err.Error(), want)
		})
	}
}

func TestLBCreate_helpMentionsPriceAndGRPCHealthChecks(t *testing.T) {
	out, err := runLB(t, nil, "lb", "create", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "$2/month")
	assert.Contains(t, out, "gRPC load balancers use TCP")
}

func TestLBRemoveTarget_needsTwoArgs(t *testing.T) {
	_, err := runLB(t, nil, "lb", "remove-target", "web")
	require.Error(t, err)
	assert.True(t, config.IsUsageError(err))
}

func TestLBUpdate_sendsOnlyAlgorithmAndSlowStart(t *testing.T) {
	_, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		algorithm := "least_requests"
		slowStart := 30
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{lbFixture()}, nil),
			m.UpdateLoadBalancer(gomock.Any(), "acme", "lb-1", &api.UpdateLoadBalancerRequest{
				Algorithm: &algorithm,
				SlowStart: &slowStart,
			}, gomock.Any()).Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(lbFixture(), nil),
		)
	}, "lb", "update", "web", "--algorithm", " Least_Requests ", "--slow-start", "30")
	require.NoError(t, err)
}

func TestLBUpdate_slowStartZeroTurnsItOff(t *testing.T) {
	_, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		off := 0
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{lbFixture()}, nil),
			m.UpdateLoadBalancer(gomock.Any(), "acme", "lb-1", &api.UpdateLoadBalancerRequest{SlowStart: &off}, gomock.Any()).
				Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(lbFixture(), nil),
		)
	}, "lb", "update", "web", "--slow-start", "0")
	require.NoError(t, err)
}

func TestLBAddTarget_weight(t *testing.T) {
	_, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		weight := 5
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{lbFixture()}, nil),
			m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-3", Slug: "web-3"}}, nil),
			m.AddLoadBalancerTargets(gomock.Any(), "acme", "lb-1", []string{"vm-3"}, &weight, gomock.Any()).
				Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(lbFixture(), nil),
		)
	}, "lb", "add-target", "web", "web-3", "--weight", "5")
	require.NoError(t, err)
}

func TestLBAddTarget_noWeightSendsNone(t *testing.T) {
	_, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{lbFixture()}, nil),
			m.ListVMs(gomock.Any(), "acme").Return([]api.VM{{UID: "vm-3", Slug: "web-3"}}, nil),
			m.AddLoadBalancerTargets(gomock.Any(), "acme", "lb-1", []string{"vm-3"}, gomock.Nil(), gomock.Any()).
				Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(lbFixture(), nil),
		)
	}, "lb", "add-target", "web", "web-3")
	require.NoError(t, err)
}

func TestLBUpdateTarget_callsWeightEndpoint(t *testing.T) {
	out, err := runLB(t, func(m *mocks.MockClientAPIMockRecorder) {
		fixture := lbFixture()
		fixture.Targets = []api.LoadBalancerTarget{{VMUID: "vm-1", VMName: "web-1", Weight: 1}}
		after := lbFixture()
		after.Targets = []api.LoadBalancerTarget{{VMUID: "vm-1", VMName: "web-1", Weight: 4}}
		gomock.InOrder(
			m.ListLoadBalancers(gomock.Any(), "acme").Return([]api.LoadBalancer{fixture}, nil),
			m.UpdateLoadBalancerTarget(gomock.Any(), "acme", "lb-1", "vm-1", 4, gomock.Any()).
				Return(api.LoadBalancerOperationResult{IsCompleted: true}, nil),
			m.GetLoadBalancer(gomock.Any(), "acme", "lb-1").Return(after, nil),
		)
	}, "lb", "update-target", "web", "web-1", "--weight", "4")
	require.NoError(t, err)
	assert.Contains(t, out, "web-1 (weight 4)")
}

func TestLBTargetWeight_usageErrors(t *testing.T) {
	cases := []struct {
		want string
		args []string
	}{
		{"--weight is required", []string{"lb", "update-target", "web", "web-1"}},
		{"weight must be between 1 and 100", []string{"lb", "update-target", "web", "web-1", "--weight", "0"}},
		{"weight must be between 1 and 100", []string{"lb", "update-target", "web", "web-1", "--weight", "101"}},
		{"usage: rumpty lb update-target", []string{"lb", "update-target", "web", "--weight", "2"}},
		{"weight must be between 1 and 100", []string{"lb", "add-target", "web", "web-3", "--weight", "0"}},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, err := runLB(t, nil, tc.args...)
			require.Error(t, err)
			assert.True(t, config.IsUsageError(err), err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

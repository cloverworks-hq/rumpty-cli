package firewall_test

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
	"github.com/cloverworks-hq/rumpty-cli/internal/firewall"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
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

func policyWithAttachment() api.FirewallPolicy {
	p := testPolicyWithRules()
	p.AttachedResources = []api.FirewallAttachment{
		{UID: "a-1", ResourceType: "vm", Resource: api.FirewallAttachmentResource{UID: "vm-1", Name: "web-1", Slug: "web-1", Status: "running"}},
	}
	return p
}

func TestList_printsTable(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	defaultPolicy := api.FirewallPolicy{UID: "fw-2", Name: "default", Slug: "default", IsDefault: true}
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{policyWithAttachment(), defaultPolicy}, nil)
	rt, out := newFirewallRuntime(t, mock)

	require.NoError(t, firewall.List(context.Background(), rt, term.OutputTable))

	assert.Equal(t, [][]string{
		{"NAME", "SLUG", "DEFAULT", "RULES", "ATTACHED"},
		{"web", "web", "no", "2", "1"},
		{"default", "default", "yes", "0", "0"},
	}, readRows(out.String()))
}

func TestList_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	want := []api.FirewallPolicy{policyWithAttachment()}
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return(want, nil)
	rt, out := newFirewallRuntime(t, mock)

	require.NoError(t, firewall.List(context.Background(), rt, term.OutputJSON))

	var got []api.FirewallPolicy
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, want, got)
}

func TestList_emptyPolicies(t *testing.T) {
	tests := []struct {
		name   string
		format term.OutputFormat
		want   string
	}{
		{"table", term.OutputTable, "No firewall policies.\n"},
		{"json", term.OutputJSON, "[]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{}, nil)
			rt, out := newFirewallRuntime(t, mock)

			require.NoError(t, firewall.List(context.Background(), rt, tt.format))

			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestList_returnsAPIError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	apiErr := &api.Error{StatusCode: 403, Message: "not allowed"}
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return(nil, apiErr)
	rt, out := newFirewallRuntime(t, mock)

	require.ErrorIs(t, firewall.List(context.Background(), rt, term.OutputTable), apiErr)
	assert.Empty(t, out.String())
}

func TestGet_printsDetailsRulesAndAttachments(t *testing.T) {
	for _, ref := range []string{"web", "fw-1"} {
		t.Run(ref, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{testPolicy()}, nil)
			mock.EXPECT().GetFirewallPolicy(gomock.Any(), "prod-team", "fw-1").Return(policyWithAttachment(), nil)
			rt, out := newFirewallRuntime(t, mock)

			require.NoError(t, firewall.Get(context.Background(), rt, ref, term.OutputTable))

			assert.Equal(t, [][]string{
				{"Name:", "web"},
				{"Slug:", "web"},
				{"UID:", "fw-1"},
				{"Default:", "no"},
				{"Description:", "-"},
				{"RULE", "DIRECTION", "SOURCE", "DESCRIPTION"},
				{"tcp/80", "inbound", "0.0.0.0/0", "-"},
				{"tcp/22", "inbound", "0.0.0.0/0", "-"},
				{"TYPE", "NAME", "STATUS"},
				{"vm", "web-1", "running"},
			}, readRows(out.String()))
		})
	}
}

func TestGet_saysWhenThereAreNoRulesOrAttachments(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{testPolicy()}, nil)
	mock.EXPECT().GetFirewallPolicy(gomock.Any(), "prod-team", "fw-1").Return(testPolicy(), nil)
	rt, out := newFirewallRuntime(t, mock)

	require.NoError(t, firewall.Get(context.Background(), rt, "web", term.OutputTable))

	rows := readRows(out.String())
	assert.Contains(t, rows, []string{"No", "rules."})
	assert.Contains(t, rows, []string{"Not", "attached", "to", "anything."})
}

func TestGet_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	want := policyWithAttachment()
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{testPolicy()}, nil)
	mock.EXPECT().GetFirewallPolicy(gomock.Any(), "prod-team", "fw-1").Return(want, nil)
	rt, out := newFirewallRuntime(t, mock)

	require.NoError(t, firewall.Get(context.Background(), rt, "web", term.OutputJSON))

	var got api.FirewallPolicy
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, want, got)
}

func TestGet_unknownPolicyDoesNotFetchDetails(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{testPolicy()}, nil)
	rt, out := newFirewallRuntime(t, mock)

	err := firewall.Get(context.Background(), rt, "nope", term.OutputTable)

	require.ErrorContains(t, err, `no firewall policy "nope"`)
	assert.Empty(t, out.String())
}

func TestGet_returnsAPIErrors(t *testing.T) {
	apiErr := &api.Error{StatusCode: 500, Message: "boom"}
	tests := []struct {
		name   string
		expect func(*mocks.MockClientAPI)
	}{
		{"listing", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return(nil, apiErr)
		}},
		{"fetching", func(m *mocks.MockClientAPI) {
			m.EXPECT().ListFirewallPolicies(gomock.Any(), "prod-team").Return([]api.FirewallPolicy{testPolicy()}, nil)
			m.EXPECT().GetFirewallPolicy(gomock.Any(), "prod-team", "fw-1").Return(api.FirewallPolicy{}, apiErr)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := mocks.NewMockClientAPI(gomock.NewController(t))
			tt.expect(mock)
			rt, out := newFirewallRuntime(t, mock)

			require.ErrorIs(t, firewall.Get(context.Background(), rt, "web", term.OutputTable), apiErr)
			assert.Empty(t, out.String())
		})
	}
}

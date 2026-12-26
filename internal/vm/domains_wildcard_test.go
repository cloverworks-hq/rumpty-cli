package vm_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

var wildcardDomain = api.VMCustomDomain{
	UID:             "dom-w",
	DomainName:      "*.example.com",
	Status:          "pending",
	VerificationTXT: "tok-w",
	Wildcard:        true,
	ChallengeTarget: "abc123.challenge.example.net",
	DNSRecords: []api.DNSRecord{
		{Type: "CNAME", Name: "*.example.com", Value: "", Purpose: "routing"},
		{Type: "CNAME", Name: "_acme-challenge.example.com", Value: "abc123.challenge.example.net", Purpose: "certificate"},
		{Type: "TXT", Name: "rumpty-challenge.example.com", Value: "tok-w", Purpose: "ownership"},
	},
}

var wildcardLines = []string{
	"CNAME *.example.com   web-1.rumptycloud.app",
	"CNAME _acme-challenge.example.com   abc123.challenge.example.net",
	"TXT   rumpty-challenge.example.com   tok-w",
}

func TestAddDomain_wildcardPrintsAllThreeRecords(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().AddVMCustomDomain(gomock.Any(), "acme", "vm-1", "*.example.com").Return(wildcardDomain, nil)

	out := &bytes.Buffer{}
	require.NoError(t, vm.AddDomain(context.Background(), addRuntime(mock, out), "web-1", "*.example.com", term.OutputTable))
	for _, want := range wildcardLines {
		assert.Contains(t, out.String(), want)
	}
	assert.NotContains(t, out.String(), "rumpty-challenge.*.example.com")
}

func TestListDomains_wildcardShowsRecords(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().ListVMCustomDomains(gomock.Any(), "acme", "vm-1").Return([]api.VMCustomDomain{appDomain, wildcardDomain}, nil)

	out := &bytes.Buffer{}
	require.NoError(t, vm.ListDomains(context.Background(), addRuntime(mock, out), "web-1", term.OutputTable))
	assert.Contains(t, out.String(), "*.example.com needs these DNS records:")
	for _, want := range wildcardLines {
		assert.Contains(t, out.String(), want)
	}
	assert.NotContains(t, out.String(), "rumpty-challenge.*.example.com")
	assert.NotContains(t, out.String(), "app.example.com needs these DNS records")
}

func TestListDomains_liveWildcardHidesRecords(t *testing.T) {
	live := wildcardDomain
	live.Status = "active"
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().ListVMCustomDomains(gomock.Any(), "acme", "vm-1").Return([]api.VMCustomDomain{live}, nil)

	out := &bytes.Buffer{}
	require.NoError(t, vm.ListDomains(context.Background(), addRuntime(mock, out), "web-1", term.OutputTable))
	assert.NotContains(t, out.String(), "needs these DNS records")
}

func TestVerifyDomain_wildcardFailureListsAllRecords(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().ListVMCustomDomains(gomock.Any(), "acme", "vm-1").Return([]api.VMCustomDomain{wildcardDomain}, nil)
	mock.EXPECT().VerifyVMCustomDomain(gomock.Any(), "acme", "vm-1", "dom-w", gomock.Any()).Return(api.VMOperationResult{}, errors.New("CNAME record has not propagated"))

	errOut := &bytes.Buffer{}
	err := vm.VerifyDomain(context.Background(), deleteRuntime(mock, errOut), "web-1", "*.example.com")
	require.Error(t, err)
	for _, want := range wildcardLines {
		assert.Contains(t, errOut.String(), want)
	}
}

func TestAddDomain_wildcardWithoutAddressKeepsRoutingRecord(t *testing.T) {
	noAddress := domainVM
	noAddress.AppURL = ""
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{noAddress}, nil).AnyTimes()
	mock.EXPECT().AddVMCustomDomain(gomock.Any(), "acme", "vm-1", "*.example.com").Return(wildcardDomain, nil)

	out := &bytes.Buffer{}
	require.NoError(t, vm.AddDomain(context.Background(), addRuntime(mock, out), "web-1", "*.example.com", term.OutputTable))
	assert.Contains(t, out.String(), "CNAME *.example.com   (shows once the VM has a public address")
	assert.Contains(t, out.String(), wildcardLines[1])
	assert.Contains(t, out.String(), wildcardLines[2])
}

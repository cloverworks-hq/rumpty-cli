package vm_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

var (
	domainVM  = api.VM{UID: "vm-1", Slug: "web-1", DisplayStatus: "running", AppURL: "https://web-1.rumptycloud.app"}
	appDomain = api.VMCustomDomain{UID: "dom-1", DomainName: "app.example.com", Status: "pending", VerificationTXT: "tok-123"}
)

func expectDomainLookup(mock *mocks.MockClientAPI) *gomock.Call {
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	return mock.EXPECT().ListVMCustomDomains(gomock.Any(), "acme", "vm-1").Return([]api.VMCustomDomain{appDomain}, nil)
}

func TestVerifyDomain_goesLive(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectDomainLookup(mock)
	mock.EXPECT().VerifyVMCustomDomain(gomock.Any(), "acme", "vm-1", "dom-1", gomock.Any()).Return(api.VMOperationResult{OperationID: "op-1"}, nil)
	mock.EXPECT().GetOperation(gomock.Any(), "acme", "op-1").Return(api.Operation{Status: "succeeded"}, nil).AnyTimes()

	errOut := &bytes.Buffer{}
	require.NoError(t, vm.VerifyDomain(context.Background(), deleteRuntime(mock, errOut), "web-1", "APP.example.com"))
	assert.Contains(t, errOut.String(), "Verified app.example.com")
}

func TestVerifyDomain_failureListsRecords(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectDomainLookup(mock)
	mock.EXPECT().VerifyVMCustomDomain(gomock.Any(), "acme", "vm-1", "dom-1", gomock.Any()).Return(api.VMOperationResult{}, errors.New("TXT record not found"))

	errOut := &bytes.Buffer{}
	err := vm.VerifyDomain(context.Background(), deleteRuntime(mock, errOut), "web-1", "app.example.com")
	require.ErrorContains(t, err, "TXT record not found")
	// The records go to the terminal: the error printer shows only the API's message.
	for _, want := range []string{"rumpty-challenge.app.example.com", "tok-123", "CNAME app.example.com", "web-1.rumptycloud.app"} {
		assert.Contains(t, errOut.String(), want)
	}
}

func TestVerifyDomain_unknownDomain(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectDomainLookup(mock)
	// No VerifyVMCustomDomain expectation: calling it fails the test.
	err := vm.VerifyDomain(context.Background(), deleteRuntime(mock, io.Discard), "web-1", "nope.example.com")
	require.ErrorContains(t, err, `no custom domain "nope.example.com" on web-1`)
}

func TestDeleteDomain_refusesWithoutYesWhenNotInteractive(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	expectDomainLookup(mock)
	// No DeleteVMCustomDomain expectation: calling it fails the test.
	err := vm.DeleteDomain(context.Background(), deleteRuntime(mock, io.Discard), "web-1", "app.example.com", false)
	require.ErrorContains(t, err, "refusing to remove app.example.com from web-1 without confirmation; pass --yes")
}

func TestDeleteDomain_withYesRemovesAndWaits(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	lookup := expectDomainLookup(mock)
	del := mock.EXPECT().DeleteVMCustomDomain(gomock.Any(), "acme", "vm-1", "dom-1", gomock.Any()).Return(api.VMOperationResult{OperationID: "op-2"}, nil).After(lookup)
	// Done once the domain is no longer listed; the operation's status is not consulted.
	mock.EXPECT().ListVMCustomDomains(gomock.Any(), "acme", "vm-1").Return([]api.VMCustomDomain{}, nil).After(del)

	errOut := &bytes.Buffer{}
	require.NoError(t, vm.DeleteDomain(context.Background(), deleteRuntime(mock, errOut), "web-1", "dom-1", true))
	assert.Contains(t, errOut.String(), "Removed app.example.com from web-1")
}

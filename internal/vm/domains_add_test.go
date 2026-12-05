package vm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/cloverworks-hq/rumpty-cli/internal/vm"
)

func addRuntime(mock *mocks.MockClientAPI, out io.Writer) *app.Runtime {
	return &app.Runtime{
		Config:    &config.Config{Token: "tok", Workspace: "acme"},
		Streams:   term.Streams{In: strings.NewReader(""), Out: out, ErrOut: io.Discard},
		APIClient: mock,
	}
}

func TestAddDomain_printsRecordsAndNextStep(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().AddVMCustomDomain(gomock.Any(), "acme", "vm-1", "app.example.com").Return(appDomain, nil)

	out := &bytes.Buffer{}
	require.NoError(t, vm.AddDomain(context.Background(), addRuntime(mock, out), "web-1", " app.example.com ", term.OutputTable))
	for _, want := range []string{"Added app.example.com to web-1", "TXT   rumpty-challenge.app.example.com   tok-123", "CNAME app.example.com   web-1.rumptycloud.app", "rumpty vm domain verify web-1 app.example.com"} {
		assert.Contains(t, out.String(), want)
	}
}

func TestAddDomain_reportsAPIError(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().AddVMCustomDomain(gomock.Any(), "acme", "vm-1", "app.example.com").Return(api.VMCustomDomain{}, errors.New("domain name is already registered"))
	err := vm.AddDomain(context.Background(), addRuntime(mock, io.Discard), "web-1", "app.example.com", term.OutputTable)
	require.ErrorContains(t, err, "domain name is already registered")
}

func TestAddDomain_json(t *testing.T) {
	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().ListVMs(gomock.Any(), "acme").Return([]api.VM{domainVM}, nil).AnyTimes()
	mock.EXPECT().AddVMCustomDomain(gomock.Any(), "acme", "vm-1", "app.example.com").Return(appDomain, nil)
	out := &bytes.Buffer{}
	require.NoError(t, vm.AddDomain(context.Background(), addRuntime(mock, out), "web-1", "app.example.com", term.OutputJSON))
	var got api.VMCustomDomain
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	assert.Equal(t, "dom-1", got.UID)
	assert.Equal(t, "tok-123", got.VerificationTXT)
}

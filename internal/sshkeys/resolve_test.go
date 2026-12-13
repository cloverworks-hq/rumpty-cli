package sshkeys_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/sshkeys"
)

func TestResolveUIDs(t *testing.T) {
	const (
		uidA = "019a7b10-2c3d-7e4f-8a9b-0c1d2e3f4a51"
		uidB = "019a7b10-2c3d-7e4f-8a9b-0c1d2e3f4a52"
		uidC = "019a7b10-2c3d-7e4f-8a9b-0c1d2e3f4a53"
	)
	keys := []api.SSHKey{
		{UID: uidA, Name: "laptop"},
		{UID: uidB, Name: "ci"},
		{UID: uidC, Name: "ci"},
	}
	cases := []struct {
		name    string
		refs    []string
		keys    []api.SSHKey
		listErr error
		noList  bool
		want    []string
		wantErr string
	}{
		{name: "uids pass through without listing", refs: []string{uidA, uidB, uidA}, noList: true, want: []string{uidA, uidB}},
		{name: "unique name", refs: []string{"laptop"}, keys: keys, want: []string{uidA}},
		{name: "duplicate name", refs: []string{"ci"}, keys: keys, wantErr: `ssh key name "ci" matches 2 keys; use a UID: ` + uidB + ", " + uidC},
		{name: "not found", refs: []string{"nope"}, keys: keys, wantErr: `ssh key "nope" not found; your keys: laptop, ci`},
		{name: "empty key list", refs: []string{"nope"}, keys: []api.SSHKey{}, wantErr: `ssh key "nope" not found; workspace prod-team has no ssh keys, add one with: rumpty ssh-key add`},
		{name: "names are case sensitive", refs: []string{"Laptop"}, keys: keys, wantErr: `ssh key "Laptop" not found`},
		{name: "mixed name and uid", refs: []string{"laptop", uidC}, keys: keys, want: []string{uidA, uidC}},
		{name: "same key by name and uid is deduplicated", refs: []string{uidA, "laptop"}, keys: keys, want: []string{uidA}},
		{name: "unknown uid among names passes through", refs: []string{"laptop", "019a7b10-2c3d-7e4f-8a9b-0c1d2e3f4a59"}, keys: keys, want: []string{uidA, "019a7b10-2c3d-7e4f-8a9b-0c1d2e3f4a59"}},
		{name: "upper-case uid among names", refs: []string{"ci", strings.ToUpper(uidA)}, keys: keys[:2], want: []string{uidB, uidA}},
		{name: "unnamed keys are left out of the list", refs: []string{"nope"}, keys: []api.SSHKey{{UID: uidA}, {UID: uidB, Name: "ci"}}, wantErr: `ssh key "nope" not found; your keys: ci`},
		{name: "list error is surfaced", refs: []string{"laptop"}, listErr: errors.New("boom"), wantErr: "boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := mocks.NewMockClientAPI(ctrl)
			if !tc.noList {
				mock.EXPECT().ListSSHKeys(gomock.Any(), "prod-team").Return(tc.keys, tc.listErr)
			}
			rt, _ := newAddRuntime(t, mock)

			got, err := sshkeys.ResolveUIDs(context.Background(), rt, tc.refs)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

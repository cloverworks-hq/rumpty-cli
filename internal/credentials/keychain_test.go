package credentials_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func readCredentialsFile(t *testing.T) string {
	t.Helper()
	path, err := credentials.Path()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestSave_keepsTokenInKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	defer credentials.UseMockKeychain(nil)()

	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "secret-token", Username: "alice"}))
	assert.NotContains(t, readCredentialsFile(t), "secret-token")

	stored, ok := credentials.LoadSecret(credentials.APIKeyAccount())
	require.True(t, ok)
	assert.Equal(t, "secret-token", stored)

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "secret-token", creds.Token)
	assert.Equal(t, "alice", creds.Username)

	require.NoError(t, credentials.Clear())
	_, ok = credentials.LoadSecret(credentials.APIKeyAccount())
	assert.False(t, ok)
}

func TestLoad_movesFileTokenIntoKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	require.NoError(t, credentials.Save(credentials.File{Token: "old-token"}))
	require.Contains(t, readCredentialsFile(t), "old-token")

	t.Setenv(credentials.EnvNoKeychain, "")
	defer credentials.UseMockKeychain(nil)()

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "old-token", creds.Token)
	assert.NotContains(t, readCredentialsFile(t), "old-token")

	stored, ok := credentials.LoadSecret(credentials.APIKeyAccount())
	require.True(t, ok)
	assert.Equal(t, "old-token", stored)
}

func TestSave_fallsBackToFileWithoutKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	defer credentials.UseMockKeychain(errors.New("no secret service"))()

	require.NoError(t, credentials.Save(credentials.File{Token: "file-token"}))
	assert.Contains(t, readCredentialsFile(t), "file-token")

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "file-token", creds.Token)
}

func TestLoad_reportsKeychainReadFailure(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	restore := credentials.UseMockKeychain(nil)
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "secret-token"}))
	restore()
	defer credentials.UseMockKeychain(errors.New("keychain is locked"))()

	creds, err := credentials.Load()
	require.ErrorIs(t, err, credentials.ErrKeychainRead)
	require.EqualError(t, err, "could not read your saved login from the keychain: keychain is locked")
	assert.Empty(t, creds.Token)
	assert.Equal(t, "https://api.example", creds.APIURL)
}

func TestLoad_unreadableSharedLoginIsKeptForLater(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := credentials.Dir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	legacy := `{"api_url":"https://api.example","token_in_keychain":true}` + "\n"
	path, err := credentials.Path()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(legacy), 0o600))
	defer credentials.UseMockKeychain(errors.New("keychain is locked"))()

	_, err = credentials.Load()
	require.ErrorIs(t, err, credentials.ErrKeychainRead)
	assert.Equal(t, legacy, readCredentialsFile(t))
}

func TestLoad_missingKeychainItemIsNotAnError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	defer credentials.UseMockKeychain(nil)()
	require.NoError(t, credentials.Save(credentials.File{Token: "secret-token"}))
	credentials.DeleteSecret(credentials.APIKeyAccount())

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)
}

func TestSave_optOutKeepsTokenInFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	defer credentials.UseMockKeychain(nil)()

	require.NoError(t, credentials.Save(credentials.File{Token: "file-token"}))
	assert.Contains(t, readCredentialsFile(t), "file-token")
}

func TestAPIKeyAccount_defaultDirKeepsTheOriginalName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	assert.Equal(t, "api-key", credentials.APIKeyAccount())

	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	assert.Equal(t, "api-key", credentials.APIKeyAccount(), "XDG_CONFIG_HOME pointing at ~/.config is the default dir")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	other := credentials.APIKeyAccount()
	assert.NotEqual(t, "api-key", other)
	assert.Equal(t, other, credentials.APIKeyAccount(), "stable for the same directory")
}

func TestTwoConfigDirsKeepSeparateLogins(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "main-token"}))

	second := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", second)
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "second-token"}))

	t.Setenv("XDG_CONFIG_HOME", "")
	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "main-token", creds.Token, "logging in elsewhere must not replace the main login")

	t.Setenv("XDG_CONFIG_HOME", second)
	creds, err = credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "second-token", creds.Token)

	require.NoError(t, credentials.Clear())
	t.Setenv("XDG_CONFIG_HOME", "")
	creds, err = credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "main-token", creds.Token, "logging out elsewhere must not sign out the main login")
}

func TestLoad_copiesLegacySharedLoginToItsOwnAccount(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// An older version saved this directory's token under the shared "api-key".
	require.True(t, credentials.StoreSecret("api-key", "legacy-token"))
	path, err := credentials.Path()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(`{"api_url":"https://api.example","token_in_keychain":true}`), 0o600))

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "legacy-token", creds.Token)
	own, ok := credentials.LoadSecret(credentials.APIKeyAccount())
	require.True(t, ok)
	assert.Equal(t, "legacy-token", own)
	shared, ok := credentials.LoadSecret("api-key")
	require.True(t, ok, "the default directory's login stays")
	assert.Equal(t, "legacy-token", shared)

	// The copy happens once: the file now names this directory's account,
	// so losing that item later must not pull the shared login in again.
	assert.Contains(t, readCredentialsFile(t), credentials.APIKeyAccount())
	assert.NotContains(t, readCredentialsFile(t), "token_in_keychain")
	credentials.DeleteSecret(credentials.APIKeyAccount())
	creds, err = credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)
}

func TestLoad_neverBorrowsTheMainLoginForASecondDir(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "main-token"}))

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "second-token"}))
	credentials.DeleteSecret(credentials.APIKeyAccount())

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token, "a missing item means not logged in, not the main login")
}

func TestLoad_fileCopiedFromAnotherDirIsNotLoggedIn(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	first := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", first)
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "first-token"}))
	data := readCredentialsFile(t)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := credentials.Path()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)
}

func TestSave_onlyTheDefaultDirTellsOlderVersionsAboutTheKeychain(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	require.NoError(t, credentials.Save(credentials.File{Token: "main-token"}))
	assert.Contains(t, readCredentialsFile(t), `"token_in_keychain": true`)
	assert.Contains(t, readCredentialsFile(t), `"keychain_account": "api-key"`)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, credentials.Save(credentials.File{Token: "second-token"}))
	assert.NotContains(t, readCredentialsFile(t), "token_in_keychain", "an older CLI here would read the main login")
}

func TestAPIKeyAccount_followsSymlinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(real, link))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", real)
	want := credentials.APIKeyAccount()
	t.Setenv("XDG_CONFIG_HOME", link)
	assert.Equal(t, want, credentials.APIKeyAccount())
}

func legacyFile(t *testing.T, body string) {
	t.Helper()
	path, err := credentials.Path()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

func TestLoad_upgradesTheDefaultDirLoginInPlace(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	require.True(t, credentials.StoreSecret("api-key", "main-token"))
	legacyFile(t, `{"api_url":"https://api.example","token_in_keychain":true,"username":"alice"}`)

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Equal(t, "main-token", creds.Token)
	assert.Equal(t, "alice", creds.Username)
	assert.Equal(t, "https://api.example", creds.APIURL)
	file := readCredentialsFile(t)
	assert.Contains(t, file, `"keychain_account": "api-key"`)
	assert.Contains(t, file, `"token_in_keychain": true`, "older versions can still read the main login")
	assert.Contains(t, file, `"username": "alice"`)
}

func TestLoad_legacySecondDirWithNothingToMigrateStaysLoggedOut(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	second := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", second)
	legacyFile(t, `{"api_url":"https://api.example","token_in_keychain":true}`)

	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)

	// Logging in to the default directory later must not reach the second one.
	t.Setenv("XDG_CONFIG_HOME", "")
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "main-token"}))
	t.Setenv("XDG_CONFIG_HOME", second)
	creds, err = credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)
}

func TestLoad_newFileWithKeychainTurnedOffIsLoggedOut(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, credentials.Save(credentials.File{APIURL: "https://api.example", Token: "second-token"}))

	t.Setenv(credentials.EnvNoKeychain, "1")
	creds, err := credentials.Load()
	require.NoError(t, err)
	assert.Empty(t, creds.Token)
	assert.Equal(t, "https://api.example", creds.APIURL)
}

func TestKeychainAvailable_ValuesOptOut(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()

	cases := []struct {
		value string
		want  bool
	}{
		{"", true},
		{"0", true},
		{"false", true},
		{"FALSE", true},
		{"no", true},
		{"off", true},
		{"invalid", true},
		{"1", false},
		{"true", false},
		{"TRUE", false},
		{"yes", false},
		{"on", false},
		{" On ", false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv(credentials.EnvNoKeychain, tc.value)
			assert.Equal(t, tc.want, credentials.KeychainAvailable())
		})
	}
}

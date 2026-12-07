package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/cloverworks-hq/rumpty-cli/internal/api/mocks"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

func TestRevokeSavedKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, saveBucketKey("b1", &BucketKey{UID: "key-1", Workspace: "acme", AccessKeyID: "AK1", Bucket: "backups"}))
	require.NoError(t, saveBucketKey("b2", &BucketKey{UID: "key-2", Workspace: "acme", AccessKeyID: "AK2", Bucket: "photos"}))
	require.NoError(t, saveBucketKey("b3", &BucketKey{AccessKeyID: "AK3", Bucket: "legacy"}))

	mock := mocks.NewMockClientAPI(gomock.NewController(t))
	mock.EXPECT().RevokeAssetAccessKey(gomock.Any(), "acme", "key-1").Return(nil)
	mock.EXPECT().RevokeAssetAccessKey(gomock.Any(), "acme", "key-2").Return(errors.New("forbidden"))

	notRevoked, err := RevokeSavedKeys(context.Background(), mock)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"access key AK2 for bucket photos",
		"access key AK3 for bucket legacy",
	}, notRevoked)

	path, err := keysFilePath()
	require.NoError(t, err)
	assert.NoFileExists(t, path)
}

func TestRevokeSavedKeys_withoutSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, saveBucketKey("b1", &BucketKey{UID: "key-1", Workspace: "acme", AccessKeyID: "AK1", Bucket: "backups"}))

	notRevoked, err := RevokeSavedKeys(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"access key AK1 for bucket backups"}, notRevoked)

	path, err := keysFilePath()
	require.NoError(t, err)
	_, statErr := os.Stat(path)
	assert.True(t, os.IsNotExist(statErr))
}

func TestBucketKey_secretInKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	defer credentials.UseMockKeychain(nil)()

	key := BucketKey{UID: "k1", Workspace: "acme", AccessKeyID: "AK1", SecretAccessKey: "bucket-secret", Endpoint: "https://s3.example", Bucket: "backups"}
	require.NoError(t, saveBucketKey("b1", &key))

	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "bucket-secret")

	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "bucket-secret", loaded.SecretAccessKey)

	dropBucketKey("b1")
	_, ok = credentials.LoadSecret(bucketKeyAccount("b1"))
	assert.False(t, ok)
}

func TestBucketKey_movesFileSecretIntoKeychain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(credentials.EnvNoKeychain, "1")
	key := BucketKey{AccessKeyID: "AK1", SecretAccessKey: "old-secret", Endpoint: "https://s3.example", Bucket: "backups"}
	require.NoError(t, saveBucketKey("b1", &key))

	t.Setenv(credentials.EnvNoKeychain, "")
	defer credentials.UseMockKeychain(nil)()

	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "old-secret", loaded.SecretAccessKey)

	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "old-secret")
}

func useDefaultConfigDir(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
}

func writeKeysForTest(t *testing.T, body string) {
	t.Helper()
	path, err := keysFilePath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

func TestBucketKey_twoConfigDirsKeepSeparateSecrets(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	require.Equal(t, "bucket:b1", bucketKeyAccount("b1"))
	main := BucketKey{AccessKeyID: "AK-main", SecretAccessKey: "main-secret", Endpoint: "https://s3.example", Bucket: "backups"}
	require.NoError(t, saveBucketKey("b1", &main))

	second := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", second)
	require.NotEqual(t, "bucket:b1", bucketKeyAccount("b1"))
	other := BucketKey{AccessKeyID: "AK-second", SecretAccessKey: "second-secret", Endpoint: "https://s3.example", Bucket: "backups"}
	require.NoError(t, saveBucketKey("b1", &other))

	t.Setenv("XDG_CONFIG_HOME", "")
	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "main-secret", loaded.SecretAccessKey, "saving in another directory must not replace the main secret")

	t.Setenv("XDG_CONFIG_HOME", second)
	loaded, ok = loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "second-secret", loaded.SecretAccessKey)

	dropBucketKey("b1")
	_, ok = loadBucketKey("b1")
	assert.False(t, ok)

	t.Setenv("XDG_CONFIG_HOME", "")
	loaded, ok = loadBucketKey("b1")
	require.True(t, ok, "forgetting the key in another directory must not touch the main one")
	assert.Equal(t, "main-secret", loaded.SecretAccessKey)
}

func TestBucketKey_revokeInOneDirLeavesTheOtherSecret(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	require.NoError(t, saveBucketKey("b1", &BucketKey{AccessKeyID: "AK1", SecretAccessKey: "main-secret", Endpoint: "https://s3.example", Bucket: "backups"}))

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, saveBucketKey("b1", &BucketKey{AccessKeyID: "AK2", SecretAccessKey: "second-secret", Endpoint: "https://s3.example", Bucket: "backups"}))
	_, err := RevokeSavedKeys(context.Background(), nil)
	require.NoError(t, err)

	t.Setenv("XDG_CONFIG_HOME", "")
	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "main-secret", loaded.SecretAccessKey)
}

func TestBucketKey_upgradeKeepsTheDefaultDirSecret(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	require.True(t, credentials.StoreSecret("bucket:b1", "old-secret"))
	writeKeysForTest(t, `{"b1":{"access_key_id":"AK1","secret_in_keychain":true,"endpoint":"https://s3.example","bucket":"backups"}}`)

	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "old-secret", loaded.SecretAccessKey)
}

func TestBucketKey_upgradeCopiesTheOldSecretToASecondDir(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	// An older version saved this directory's secret under the shared item.
	require.True(t, credentials.StoreSecret("bucket:b1", "old-secret"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeKeysForTest(t, `{"b1":{"access_key_id":"AK1","secret_in_keychain":true,"endpoint":"https://s3.example","bucket":"backups"}}`)

	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "old-secret", loaded.SecretAccessKey)
	own, ok := credentials.LoadSecret(bucketKeyAccount("b1"))
	require.True(t, ok)
	assert.Equal(t, "old-secret", own)
	shared, ok := credentials.LoadSecret("bucket:b1")
	require.True(t, ok, "the shared item stays for the default directory")
	assert.Equal(t, "old-secret", shared)

	// The copy happens once: the file now names this directory's item, so
	// losing it later must not pull the shared secret in again.
	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), bucketKeyAccount("b1"))
	assert.NotContains(t, string(data), "secret_in_keychain")
	credentials.DeleteSecret(bucketKeyAccount("b1"))
	_, ok = loadBucketKey("b1")
	assert.False(t, ok)
}

func TestBucketKey_upgradeWithNothingToCopyNeverBorrowsTheMainSecret(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	second := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", second)
	writeKeysForTest(t, `{"b1":{"access_key_id":"AK1","secret_in_keychain":true,"endpoint":"https://s3.example","bucket":"backups"}}`)
	_, ok := loadBucketKey("b1")
	require.False(t, ok)

	t.Setenv("XDG_CONFIG_HOME", "")
	require.NoError(t, saveBucketKey("b1", &BucketKey{AccessKeyID: "AK-main", SecretAccessKey: "main-secret", Endpoint: "https://s3.example", Bucket: "backups"}))
	t.Setenv("XDG_CONFIG_HOME", second)
	_, ok = loadBucketKey("b1")
	assert.False(t, ok)
}

func TestBucketKey_upgradeRetriesAfterAKeychainErrorThatIsNotNotFound(t *testing.T) {
	restore := credentials.UseMockKeychain(errors.New("user denied keychain access"))
	t.Cleanup(restore)
	useDefaultConfigDir(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeKeysForTest(t, `{"b1":{"access_key_id":"AK1","secret_in_keychain":true,"endpoint":"https://s3.example","bucket":"backups"}}`)

	_, ok := loadBucketKey("b1")
	require.False(t, ok)
	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "secret_in_keychain", "a failed read must not be recorded as no secret")
	restore()

	// Once the keychain answers again, the old secret is still copied.
	defer credentials.UseMockKeychain(nil)()
	require.True(t, credentials.StoreSecret("bucket:b1", "old-secret"))
	loaded, ok := loadBucketKey("b1")
	require.True(t, ok)
	assert.Equal(t, "old-secret", loaded.SecretAccessKey)
}

func TestBucketKey_fileCopiedFromAnotherDirHasNoSecret(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, saveBucketKey("b1", &BucketKey{AccessKeyID: "AK1", SecretAccessKey: "first-secret", Endpoint: "https://s3.example", Bucket: "backups"}))
	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeKeysForTest(t, string(data))
	_, ok := loadBucketKey("b1")
	assert.False(t, ok)
}

func TestBucketKey_onlyTheDefaultDirTellsOlderVersionsAboutTheKeychain(t *testing.T) {
	defer credentials.UseMockKeychain(nil)()
	useDefaultConfigDir(t)
	key := BucketKey{AccessKeyID: "AK1", SecretAccessKey: "secret", Endpoint: "https://s3.example", Bucket: "backups"}
	require.NoError(t, saveBucketKey("b1", &key))
	path, err := keysFilePath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"secret_in_keychain": true`)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.NoError(t, saveBucketKey("b1", &key))
	path, err = keysFilePath()
	require.NoError(t, err)
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "secret_in_keychain", "an older CLI here would read the main secret")
}

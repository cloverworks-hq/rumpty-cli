package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

const keysFileName = "s3-keys.json"

type BucketKey struct {
	UID              string `json:"uid,omitempty"`
	Workspace        string `json:"workspace,omitempty"`
	AccessKeyID      string `json:"access_key_id"`
	SecretAccessKey  string `json:"secret_access_key,omitempty"`
	SecretInKeychain bool   `json:"secret_in_keychain,omitempty"`
	// KeychainAccount names the keychain item this directory's secret is in.
	// Files written before it existed shared the "bucket:<uid>" item.
	KeychainAccount string `json:"keychain_account,omitempty"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
}

func loadBucketKey(bucketUID string) (BucketKey, bool) {
	keys, err := loadKeysFile()
	if err != nil {
		return BucketKey{}, false
	}
	key, ok := keys[bucketUID]
	if !ok {
		return BucketKey{}, false
	}
	account := bucketKeyAccount(bucketUID)
	switch {
	case key.KeychainAccount != "":
		// Only this directory's own item is read. A missing item, or a file
		// copied from another directory, means no key.
		if key.KeychainAccount == account {
			key.SecretAccessKey, _ = credentials.LoadSecret(account)
		}
	case key.SecretInKeychain && account == legacyBucketKeyAccount(bucketUID):
		key.SecretAccessKey, _ = credentials.LoadSecret(account)
	case key.SecretInKeychain:
		// Written by a version that kept every directory's secret in the
		// shared "bucket:<uid>" item. Copy it to this directory's own item
		// once; the entry records the account, so this never runs again here.
		secret, err := credentials.LookupSecret(legacyBucketKeyAccount(bucketUID))
		switch {
		case err == nil && credentials.StoreSecret(account, secret):
			key.SecretAccessKey = secret
			recordBucketKeyAccount(keys, bucketUID, &key, account)
		case err == nil:
			// The keychain took the read but not the write: use the secret
			// for this run without writing it anywhere else.
			key.SecretAccessKey = secret
		case errors.Is(err, credentials.ErrSecretNotFound):
			// Nothing to copy. Record that this directory has no secret, so a
			// later key saved by another directory isn't picked up here.
			recordBucketKeyAccount(keys, bucketUID, &key, account)
		}
		// Any other error (a denied or timed-out keychain prompt) records
		// nothing, so a failed read is never saved as "no secret". The caller
		// may still mint a new key for this run.
	case key.SecretAccessKey != "" && credentials.KeychainAvailable():
		// Move a secret saved by an older version into the keychain.
		_ = saveBucketKey(bucketUID, &key)
	}
	key.SecretInKeychain = false
	key.KeychainAccount = ""
	if key.AccessKeyID == "" || key.SecretAccessKey == "" || key.Endpoint == "" || key.Bucket == "" {
		return BucketKey{}, false
	}
	return key, true
}

// saveBucketKey keeps the secret in the OS keychain when one is available
// and in s3-keys.json otherwise.
func saveBucketKey(bucketUID string, key *BucketKey) error {
	keys, err := loadKeysFile()
	if err != nil {
		return err
	}
	stored := *key
	stored.SecretInKeychain = false
	stored.KeychainAccount = ""
	account := bucketKeyAccount(bucketUID)
	if stored.SecretAccessKey != "" && credentials.StoreSecret(account, stored.SecretAccessKey) {
		stored.SecretAccessKey = ""
		stored.KeychainAccount = account
		// Older versions only know secret_in_keychain and read
		// "bucket:<uid>". Set it only when that is this directory's item, so
		// an older CLI in another directory doesn't read the main one.
		stored.SecretInKeychain = account == legacyBucketKeyAccount(bucketUID)
	}
	keys[bucketUID] = stored
	return writeKeysFile(keys)
}

func dropBucketKey(bucketUID string) {
	credentials.DeleteSecret(bucketKeyAccount(bucketUID))
	keys, err := loadKeysFile()
	if err != nil {
		return
	}
	delete(keys, bucketUID)
	_ = writeKeysFile(keys)
}

// recordBucketKeyAccount rewrites the entry without its secret and with the
// keychain account it now lives in.
func recordBucketKeyAccount(keys map[string]BucketKey, bucketUID string, key *BucketKey, account string) {
	stored := *key
	stored.SecretAccessKey = ""
	stored.SecretInKeychain = false
	stored.KeychainAccount = account
	keys[bucketUID] = stored
	_ = writeKeysFile(keys)
}

// legacyBucketKeyAccount is the account every config directory used before
// secrets were kept per directory.
func legacyBucketKeyAccount(bucketUID string) string {
	return "bucket:" + bucketUID
}

// bucketKeyAccount is the keychain account for this config directory's secret.
func bucketKeyAccount(bucketUID string) string {
	return credentials.ScopedAccount(legacyBucketKeyAccount(bucketUID))
}

func keysFilePath() (string, error) {
	dir, err := credentials.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, keysFileName), nil
}

func loadKeysFile() (map[string]BucketKey, error) {
	path, err := keysFilePath()
	if err != nil {
		return nil, err
	}
	credentials.RestrictPermissions(path)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]BucketKey{}, nil
		}
		return nil, fmt.Errorf("read bucket keys: %w", err)
	}
	keys := map[string]BucketKey{}
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("parse bucket keys: %w", err)
	}
	return keys, nil
}

func writeKeysFile(keys map[string]BucketKey) error {
	path, err := keysFilePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := credentials.WriteSecretFile(path, data); err != nil {
		return fmt.Errorf("write bucket keys: %w", err)
	}
	return nil
}

// RevokeSavedKeys revokes the bucket access keys sync created and deletes
// the local copies. It returns a description of each key that could not be
// revoked, so the caller can tell the user to revoke it in the console.
func RevokeSavedKeys(ctx context.Context, client api.ClientAPI) ([]string, error) {
	keys, err := loadKeysFile()
	if err != nil {
		return nil, err
	}
	var notRevoked []string
	for bucketUID := range keys {
		key := keys[bucketUID]
		credentials.DeleteSecret(bucketKeyAccount(bucketUID))
		if client != nil && key.UID != "" && key.Workspace != "" {
			if err := client.RevokeAssetAccessKey(ctx, key.Workspace, key.UID); err == nil {
				continue
			}
		}
		notRevoked = append(notRevoked, fmt.Sprintf("access key %s for bucket %s", key.AccessKeyID, key.Bucket))
	}
	sort.Strings(notRevoked)

	path, err := keysFilePath()
	if err != nil {
		return notRevoked, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return notRevoked, fmt.Errorf("remove bucket keys: %w", err)
	}
	return notRevoked, nil
}

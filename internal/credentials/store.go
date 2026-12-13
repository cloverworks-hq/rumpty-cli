package credentials

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const fileName = "credentials.json"

type File struct {
	APIURL          string `json:"api_url,omitempty"`
	Token           string `json:"token,omitempty"`
	TokenInKeychain bool   `json:"token_in_keychain,omitempty"`
	// KeychainAccount names the keychain item this directory's token is in.
	// Files written before it existed shared the "api-key" item.
	KeychainAccount string `json:"keychain_account,omitempty"`
	Username        string `json:"username,omitempty"`
}

func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}

func Dir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "rumpty"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "rumpty"), nil
}

// APIKeyAccount is the keychain account holding this config directory's login.
func APIKeyAccount() string {
	return ScopedAccount(apiKeyAccount)
}

// ScopedAccount returns the keychain account for a secret that belongs to the
// current config directory. The default directory (~/.config/rumpty) keeps the
// original name so existing items keep working; any other directory gets its
// own account, so changing or deleting a secret there leaves the main
// directory's alone.
func ScopedAccount(account string) string {
	dir, err := Dir()
	if err != nil {
		return account
	}
	dir = resolvePath(dir)
	if home, err := os.UserHomeDir(); err == nil && dir == resolvePath(filepath.Join(home, ".config", "rumpty")) {
		return account
	}
	sum := sha256.Sum256([]byte(dir))
	return account + "-" + hex.EncodeToString(sum[:8])
}

// resolvePath makes path absolute and resolves symlinks in the part of it that
// exists, so one directory always maps to one keychain account.
func resolvePath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	var rest []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		rest = append(rest, filepath.Base(dir))
	}
}

// Load reads the saved login. When the token is in the keychain and the
// keychain can't be read, it returns the rest of the login with an error
// wrapping ErrKeychainRead.
func Load() (File, error) {
	path, err := Path()
	if err != nil {
		return File{}, err
	}

	RestrictPermissions(path)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{}, nil
		}
		return File{}, fmt.Errorf("read credentials: %w", err)
	}

	var creds File
	if err := json.Unmarshal(data, &creds); err != nil {
		return File{}, fmt.Errorf("parse credentials: %w", err)
	}
	account := APIKeyAccount()
	var readErr error
	switch {
	case creds.KeychainAccount != "":
		// Only this directory's own item is read. A missing item, or a file
		// copied from another directory, means not logged in.
		if creds.KeychainAccount == account {
			creds.Token, err = readSecret(account)
			readErr = keychainReadErr(err)
		}
	case creds.TokenInKeychain && account == apiKeyAccount:
		creds.Token, err = readSecret(apiKeyAccount)
		readErr = keychainReadErr(err)
		if creds.Token != "" {
			_ = Save(creds)
		}
	case creds.TokenInKeychain:
		// Written by a version that kept every directory's login in the
		// shared "api-key" item. Move it to this directory's own item once;
		// Save records the account, so this never runs again here.
		token, err := readSecret(apiKeyAccount)
		readErr = keychainReadErr(err)
		ok := err == nil
		switch {
		case readErr != nil:
			// Leave the file alone so the move is tried again next time.
		case ok && StoreSecret(account, token):
			creds.Token = token
			_ = Save(creds)
		case ok:
			// The keychain took the read but not the write: use the token for
			// this run without writing it anywhere else.
			creds.Token = token
		case KeychainAvailable():
			// Nothing to migrate. Record that this directory isn't logged in
			// so a later login in the default directory isn't picked up here.
			_ = Save(File{APIURL: creds.APIURL, Username: creds.Username})
		}
	case creds.Token != "" && KeychainAvailable():
		// Move a token saved by an older version into the keychain.
		_ = Save(creds)
	}
	creds.TokenInKeychain = false
	creds.KeychainAccount = ""
	return creds, readErr
}

// Save writes creds, keeping the token in the OS keychain when one is
// available and in the file otherwise.
func Save(creds File) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	creds.TokenInKeychain = false
	creds.KeychainAccount = ""
	account := APIKeyAccount()
	if creds.Token != "" && StoreSecret(account, creds.Token) {
		creds.Token = ""
		creds.KeychainAccount = account
		// Older versions only know token_in_keychain and read "api-key".
		// Set it only when that is this directory's item, so an older CLI
		// in another directory sees "not logged in" instead of the main
		// login.
		creds.TokenInKeychain = account == apiKeyAccount
	} else {
		DeleteSecret(account)
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if err := WriteSecretFile(filepath.Join(dir, fileName), data); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}
	return nil
}

func Clear() error {
	DeleteSecret(APIKeyAccount())
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove credentials: %w", err)
	}
	return ClearWorkspace()
}

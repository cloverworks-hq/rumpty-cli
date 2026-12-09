package credentials

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

// EnvNoKeychain keeps secrets in files instead of the OS keychain when set to
// 1, true, yes or on. Any other value leaves the keychain enabled.
const EnvNoKeychain = "RUMPTY_NO_KEYCHAIN"

const (
	keychainService = "rumpty-cli"
	keychainTimeout = 3 * time.Second
	apiKeyAccount   = "api-key"
)

var errKeychainTimeout = errors.New("keychain did not respond")

// Tests use the mock keychain explicitly instead of the real one.
var keychainEnabled = !testing.Testing()

// keychainHung is set after a keychain call times out, so the rest of the
// command doesn't wait on it again.
var keychainHung atomic.Bool

// keychainDisabledByEnv reports whether EnvNoKeychain is set to a true value.
func keychainDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvNoKeychain))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// KeychainAvailable reports whether secrets go to the OS keychain.
func KeychainAvailable() bool {
	return keychainEnabled && !keychainDisabledByEnv() && !keychainHung.Load()
}

func keychainOn() bool { return KeychainAvailable() }

// StoreSecret saves secret in the OS keychain. It returns false when no
// keychain is available, so the caller can keep the secret in a file.
func StoreSecret(account, secret string) bool {
	if !keychainOn() {
		return false
	}
	return withTimeout(func() error { return keyring.Set(keychainService, account, secret) }) == nil
}

// LoadSecret reads a secret saved with StoreSecret.
func LoadSecret(account string) (string, bool) {
	secret, err := readSecret(account)
	return secret, err == nil
}

var errKeychainOff = errors.New("keychain not in use")

// ErrSecretNotFound is the error LookupSecret returns when the keychain
// answered that nothing is saved under the account.
var ErrSecretNotFound = keyring.ErrNotFound

// LookupSecret is LoadSecret with the reason a read failed. Only
// ErrSecretNotFound means the secret is missing; any other error (no
// keychain, a denied or timed-out prompt) says nothing about whether it exists.
func LookupSecret(account string) (string, error) {
	return readSecret(account)
}

func readSecret(account string) (string, error) {
	if !keychainOn() {
		return "", errKeychainOff
	}
	var secret string
	err := withTimeout(func() error {
		var err error
		secret, err = keyring.Get(keychainService, account)
		return err
	})
	return secret, err
}

// ErrKeychainRead means a saved login's token could not be read from the
// keychain, as opposed to there being no saved login.
var ErrKeychainRead = errors.New("could not read your saved login from the keychain")

// keychainReadErr turns an error from readSecret into one wrapping
// ErrKeychainRead, or nil when the keychain simply holds no saved login.
func keychainReadErr(err error) error {
	if err == nil || errors.Is(err, keyring.ErrNotFound) || errors.Is(err, errKeychainOff) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrKeychainRead, err)
}

// DeleteSecret removes a secret saved with StoreSecret, if present.
func DeleteSecret(account string) {
	if !keychainOn() {
		return
	}
	_ = withTimeout(func() error { return keyring.Delete(keychainService, account) })
}

// withTimeout keeps a locked or unresponsive keychain (for example a Linux
// secret service waiting for an unlock prompt) from hanging the CLI.
func withTimeout(fn func() error) error {
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(keychainTimeout):
		keychainHung.Store(true)
		return errKeychainTimeout
	}
}

// UseMockKeychain swaps in an in-memory keychain until restore is called.
// failWith makes every keychain call fail with that error.
func UseMockKeychain(failWith error) (restore func()) {
	if failWith != nil {
		keyring.MockInitWithError(failWith)
	} else {
		keyring.MockInit()
	}
	prev := keychainEnabled
	keychainEnabled = true
	keychainHung.Store(false)
	return func() { keychainEnabled = prev }
}

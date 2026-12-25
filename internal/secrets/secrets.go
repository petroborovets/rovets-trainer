// Package secrets keeps API keys in the system keychain: Keychain on macOS,
// Credential Manager on Windows and the Secret Service on Linux.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	service = "rovets-trainer"
	account = "intervals.icu"

	// EnvKey overrides the keychain, for Linux machines without one.
	EnvKey = "ROVETS_TRAINER_INTERVALS_KEY"
)

// ErrNotSet means no key has been saved yet.
var ErrNotSet = errors.New("no intervals.icu key saved yet: run \"rovets-trainer setup\" first")

// IntervalsKey returns the saved API key.
func IntervalsKey() (string, error) {
	if k := strings.TrimSpace(os.Getenv(EnvKey)); k != "" {
		return k, nil
	}
	k, err := keyring.Get(service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotSet
	}
	if err != nil {
		return "", fmt.Errorf("reading the system keychain: %w (you can set %s instead)", err, EnvKey)
	}
	return k, nil
}

// SaveIntervalsKey stores the API key, replacing any earlier one.
func SaveIntervalsKey(key string) error {
	if err := keyring.Set(service, account, key); err != nil {
		return fmt.Errorf("saving to the system keychain: %w (you can set %s instead)", err, EnvKey)
	}
	return nil
}

// DeleteIntervalsKey forgets the API key. Deleting a missing key is not an error.
func DeleteIntervalsKey() error {
	if err := keyring.Delete(service, account); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("deleting from the system keychain: %w", err)
	}
	return nil
}

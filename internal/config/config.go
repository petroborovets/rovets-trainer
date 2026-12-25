// Package config stores the rider's profile as a readable JSON file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"rovets-trainer/internal/plan"
)

// ErrNoProfile means the rider has not described themselves yet.
var ErrNoProfile = errors.New("no profile yet, for example run: rovets-trainer profile -hours 6-8 -days tue,thu,sat,sun -long sun")

// ProfilePath is where the profile lives on this system.
func ProfilePath() (string, error) { return file("profile.json") }

// DatabasePath is where the plan database lives on this system.
func DatabasePath() (string, error) { return file("trainer.db") }

// LogPath is where the app writes problems while it runs in the background.
func LogPath() (string, error) { return file("app.log") }

func file(name string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rovets-trainer", name), nil
}

// LoadProfile reads and checks the profile.
func LoadProfile(path string) (plan.Profile, error) {
	var p plan.Profile
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, ErrNoProfile
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("%s: %w", path, err)
	}
	return p, p.Validate()
}

// SaveProfile checks and writes the profile. It replaces the file in one step,
// so a crash can't leave half a file.
func SaveProfile(path string, p plan.Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Theme is how the pages look. ThemeSystem follows the computer's setting.
type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

func (t Theme) valid() bool { return t == ThemeSystem || t == ThemeLight || t == ThemeDark }

// LoadTheme reads the saved theme. Without a usable one, it is ThemeSystem.
func LoadTheme(path string) Theme {
	b, _ := os.ReadFile(path)
	if t := Theme(strings.TrimSpace(string(b))); t.valid() {
		return t
	}
	return ThemeSystem
}

// SaveTheme checks and writes the theme.
func SaveTheme(path string, t Theme) error {
	if !t.valid() {
		return fmt.Errorf("%q is not a theme, choose system, light or dark", string(t))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(t+"\n"), 0o600)
}

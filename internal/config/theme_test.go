package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "theme")
	if got := LoadTheme(path); got != ThemeSystem {
		t.Errorf("without a file got %q", got)
	}
	if err := SaveTheme(path, ThemeDark); err != nil {
		t.Fatal(err)
	}
	if SaveTheme(path, "pink") == nil {
		t.Error("an unknown theme was saved")
	}
	if got := LoadTheme(path); got != ThemeDark {
		t.Errorf("got %q, want dark", got)
	}
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadTheme(path); got != ThemeSystem {
		t.Errorf("with a broken file got %q", got)
	}
}

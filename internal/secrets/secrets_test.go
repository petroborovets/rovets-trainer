package secrets

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeyLifecycle(t *testing.T) {
	keyring.MockInit() // never touch the real keychain in tests
	t.Setenv(EnvKey, "")

	if _, err := IntervalsKey(); !errors.Is(err, ErrNotSet) {
		t.Fatalf("before saving: got %v, want ErrNotSet", err)
	}
	if err := SaveIntervalsKey("abc"); err != nil {
		t.Fatal(err)
	}
	if k, err := IntervalsKey(); err != nil || k != "abc" {
		t.Fatalf("after saving: got %q, %v", k, err)
	}
	t.Setenv(EnvKey, " from-env ")
	if k, _ := IntervalsKey(); k != "from-env" {
		t.Fatalf("environment should win, got %q", k)
	}
	t.Setenv(EnvKey, "")
	for range 2 {
		if err := DeleteIntervalsKey(); err != nil {
			t.Fatal(err)
		}
	}
}

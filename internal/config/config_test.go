package config

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"rovets-trainer/internal/plan"
)

func TestProfileFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "profile.json")
	if _, err := LoadProfile(path); !errors.Is(err, ErrNoProfile) {
		t.Fatalf("got %v, want ErrNoProfile", err)
	}
	p := plan.Profile{Goal: plan.GoalFTP, MinHours: 6, MaxHours: 8, Days: []plan.Day{1, 3, 6}, LongDay: 6}
	if err := SaveProfile(path, p); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.Days = nil
	if SaveProfile(path, bad) == nil {
		t.Error("a bad profile was saved")
	}
	if got, err := LoadProfile(path); err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

package store

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/plan"
)

var monday = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)

func weeks(t *testing.T, start time.Time, n int) []plan.Week {
	t.Helper()
	w, err := plan.Build(plan.Input{Start: start, Weeks: n, Profile: plan.Profile{
		Goal: plan.GoalFTP, MinHours: 6, MaxHours: 8, Days: []plan.Day{1, 2, 3, 5, 6}, LongDay: 6}})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSaveAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "with space #1?", "trainer.db")
	want := weeks(t, monday, 2)
	s := open(t, path)
	if err := s.ReplacePlanned(want, monday); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the file is not where it should be: %v", err)
	}

	got, err := open(t, path).From(monday)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("got %d sessions, want 10", len(got))
	}
	if !reflect.DeepEqual(got[0].Session, want[0].Sessions[0]) || got[0].State != Planned || !got[5].WeekStart.Equal(monday.AddDate(0, 0, 7)) {
		t.Errorf("the plan changed on the way: %+v", got[0])
	}
}

func TestReplanningKeepsHandledSessions(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "trainer.db"))
	if err := s.ReplacePlanned(weeks(t, monday, 2), monday); err != nil {
		t.Fatal(err)
	}
	before, _ := s.From(monday)
	if err := s.MarkSent(before[0].ID, 42, "f", monday); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkSkipped(before[1].ID, monday); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplacePlanned(weeks(t, monday, 3), monday); err != nil {
		t.Fatal(err)
	}
	after, _ := s.From(monday)
	if len(after) != 15 || after[0].State != Sent || after[1].State != Skipped || after[0].ID != before[0].ID {
		t.Errorf("got %d sessions, first states %s %s", len(after), after[0].State, after[1].State)
	}
}

func TestUpgradeMakesABackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trainer.db")
	open(t, path).Close()

	released := migrations
	defer func() { migrations = released }()
	migrations = append(migrations[:len(migrations):len(migrations)], "ALTER TABLE sessions ADD COLUMN extra TEXT")
	open(t, path).Close()
	if backups, _ := filepath.Glob(fmt.Sprintf("%s.v%d.*.bak", path, len(released))); len(backups) != 1 {
		t.Errorf("got %d backups, want 1", len(backups))
	}

	migrations = released
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Errorf("an older program must refuse a newer database, got %v", err)
	}
}

func TestDataSource(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/a b/x.db":   "file:///Users/a%20b/x.db?",
		"C:/Users/a b/x.db": "file:///C:/Users/a%20b/x.db?",
	} {
		if got := dataSource(path); !strings.HasPrefix(got, want) {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

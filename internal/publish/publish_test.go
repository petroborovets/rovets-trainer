package publish

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/store"
)

type fakeCalendar struct {
	events  []intervals.Event
	saves   int
	fail    bool // save, but lose the reply
	misread bool
	lengths map[string]int
}

func (f *fakeCalendar) PlannedWorkouts(context.Context, time.Time, time.Time) ([]intervals.Event, error) {
	return f.events, nil
}

// CreateEvents always adds entries, like the real service: it has no way to
// recognise that the same workout was saved before.
func (f *fakeCalendar) CreateEvents(_ context.Context, in []intervals.Event) ([]intervals.Event, error) {
	f.saves++
	var out []intervals.Event
	for _, e := range in {
		e.ID, e.MovingSecs = 100+len(f.events), f.lengths[e.Start[:10]]
		if f.misread {
			e.MovingSecs = 1
		}
		f.events, out = append(f.events, e), append(out, e)
	}
	if f.fail {
		return nil, errors.New("no connection")
	}
	return out, nil
}

func (f *fakeCalendar) DeleteEvent(_ context.Context, id int) error {
	for i, e := range f.events {
		if e.ID == id {
			f.events = append(f.events[:i], f.events[i+1:]...)
			return nil
		}
	}
	return errors.New("not found")
}

// A Friday, three days before the plan starts.
var now = time.Date(2026, 1, 2, 18, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*store.Store, *fakeCalendar) {
	t.Helper()
	weeks, err := plan.Build(plan.Input{Start: now.AddDate(0, 0, 3), Weeks: 2, Profile: plan.Profile{
		Goal: plan.GoalFTP, MinHours: 6, MaxHours: 8, Days: []plan.Day{1, 2, 3, 5, 6}, LongDay: 6}})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "trainer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.ReplacePlanned(weeks, now); err != nil {
		t.Fatal(err)
	}
	cal := &fakeCalendar{lengths: map[string]int{}}
	for _, w := range weeks {
		for _, s := range w.Sessions {
			cal.lengths[s.Date.Format(time.DateOnly)] = int(s.Workout.Duration().Seconds())
		}
	}
	return st, cal
}

func states(t *testing.T, st *store.Store) (out string) {
	t.Helper()
	all, err := st.From(now)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		out += string(s.State[:2]) + " "
	}
	return strings.TrimSpace(out)
}

func TestSendsOneWeekOnce(t *testing.T) {
	st, cal := setup(t)
	ctx := context.Background()
	if _, err := NextWeek(ctx, cal, st, now); err != nil {
		t.Fatal(err)
	}
	if len(cal.events) != 5 || states(t, st) != "se se se se se pl pl pl pl pl" {
		t.Fatalf("%d events, states %s", len(cal.events), states(t, st))
	}
	if d := cal.events[0].Description; !strings.Contains(d, "\n\nWarmup\n- 12m ramp 45-75%\n\nMain set 4x\n- 4m 107-111%\n- 3m 50-55%\n") {
		t.Errorf("unexpected description:\n%s", d)
	}
	// Too early for week 2, and week 1 must not be sent again.
	if _, err := NextWeek(ctx, cal, st, now); err == nil || cal.saves != 1 {
		t.Errorf("second run: %v, %d saves", err, cal.saves)
	}
	if _, err := NextWeek(ctx, cal, st, now.AddDate(0, 0, 3)); err != nil || len(cal.events) != 10 {
		t.Errorf("on Monday week 2 should go: %v, %d events", err, len(cal.events))
	}
	if _, err := NextWeek(ctx, cal, st, now.AddDate(0, 0, 4)); !errors.Is(err, ErrNothingToSend) {
		t.Errorf("got %v", err)
	}
}

func TestNeverTouchesTheRidersOwnWorkouts(t *testing.T) {
	st, cal := setup(t)
	own := intervals.Event{ID: 1, ExternalID: "mine", Name: "Club ride", Start: "2026-01-06T00:00:00"}
	cal.events = []intervals.Event{own}
	results, err := NextWeek(context.Background(), cal, st, now)
	if err != nil {
		t.Fatal(err)
	}
	if cal.events[0].Name != own.Name || len(cal.events) != 5 || !strings.HasPrefix(states(t, st), "sk se se se se") {
		t.Errorf("events %d, states %s", len(cal.events), states(t, st))
	}
	if len(results) != 5 || results[0].Outcome != LeftOut || !strings.Contains(results[0].Reason, "Club ride") {
		t.Errorf("the rider was not told: %+v", results)
	}
}

func TestNoDuplicatesAfterALostReply(t *testing.T) {
	st, cal := setup(t)
	cal.fail = true
	ctx := context.Background()
	if _, err := NextWeek(ctx, cal, st, now); err == nil {
		t.Fatal("the failure was hidden")
	}
	cal.fail = false
	if _, err := NextWeek(ctx, cal, st, now); err != nil {
		t.Fatal(err)
	}
	if len(cal.events) != 5 || !strings.HasPrefix(states(t, st), "se se se se se pl") {
		t.Errorf("events %d, states %s", len(cal.events), states(t, st))
	}
}

func TestRemovesAMisreadWorkout(t *testing.T) {
	st, cal := setup(t)
	cal.misread = true
	_, err := NextWeek(context.Background(), cal, st, now)
	if err == nil || !strings.Contains(err.Error(), "so it was removed") || len(cal.events) != 0 {
		t.Errorf("got %v, %d events left", err, len(cal.events))
	}
	if !strings.HasPrefix(states(t, st), "pl") {
		t.Error("a removed workout must not count as sent")
	}
}

func (c *fakeCalendar) UpdateEvent(context.Context, intervals.Event) (intervals.Event, error) {
	panic("sending a week must never change an entry")
}

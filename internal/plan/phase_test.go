package plan

import (
	"slices"
	"testing"
	"time"
)

func withEvent(date string) Profile {
	p := rider()
	p.Event = &Event{Name: "Big ride", Date: date}
	return p
}

func TestRoadToEvent(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	weeks := build(t, Input{Profile: withEvent("2027-05-09"), Start: start, Weeks: 21, RecentLoad: 295})
	want := []Phase{General, Recovery, General, General, General, Recovery, General, General, General, Recovery,
		Specific, Specific, Specific, Recovery, Specific, Specific, Specific, Taper, EventWeek, Recovery, General}
	for i, w := range weeks {
		if w.Phase != want[i] {
			t.Errorf("week %d: got %s, want %s", i+1, w.Phase, want[i])
		}
		if i < 19 && PhaseOf(w.Start, time.Date(2027, 5, 9, 0, 0, 0, 0, time.UTC)) != w.Phase {
			t.Errorf("week %d: PhaseOf disagrees", i+1)
		}
	}
	peak, taper, race := weeks[16], weeks[17], weeks[18]
	if got := peak.Sessions[0].Workout.Name; got != "VO2max 4 x 8 min" {
		t.Errorf("the last building week has %q", got)
	}
	for _, w := range []Week{taper, race} {
		if cut := 1 - w.Duration().Hours()/peak.Duration().Hours(); cut < 0.41 || cut > 0.65 {
			t.Errorf("%s cuts %.0f%%", w.Phase, cut*100)
		}
	}
	if len(taper.Sessions) != len(peak.Sessions) || race.Duration() >= taper.Duration() {
		t.Errorf("taper: %d rides, %v then %v", len(taper.Sessions), taper.Duration(), race.Duration())
	}
	long := func(w Week) time.Duration { return w.Sessions[len(w.Sessions)-1].Workout.Duration() }
	if long(peak) <= long(weeks[8]) {
		t.Errorf("the long ride does not grow: %v then %v", long(weeks[8]), long(peak))
	}
}

func TestContinuingGivesTheSamePlan(t *testing.T) {
	for _, p := range []Profile{rider(), withEvent("2026-04-19")} {
		all := build(t, Input{Profile: p, Start: monday, Weeks: 16})
		for skip := range 12 {
			part := build(t, Input{Profile: p, Start: monday.AddDate(0, 0, 7*skip), Skip: skip, Weeks: 4})
			for i, w := range part {
				if got, want := w.Sessions, all[skip+i].Sessions; len(got) != len(want) || len(got) > 0 && got[0].Workout.Name != want[0].Workout.Name {
					t.Fatalf("skip %d week %d differs", skip, i)
				}
			}
		}
	}
}

// Every event date with many different riding weeks must leave the rider fresh.
func TestFreshForAnyEvent(t *testing.T) {
	for mask := range 128 {
		p := rider()
		p.Days = nil
		for d := range Day(7) {
			if mask&(1<<d) != 0 {
				p.Days = append(p.Days, d)
			}
		}
		if len(p.Days) < 2 {
			continue
		}
		for _, p.LongDay = range p.Days {
			for ahead := range 30 {
				event := monday.AddDate(0, 0, ahead)
				p.Event = &Event{Name: "x", Date: event.Format(time.DateOnly)}
				weeks := build(t, Input{Profile: p, Start: monday, Weeks: 6, RecentLoad: 300})
				for _, w := range weeks {
					for _, s := range w.Sessions {
						if err := s.Workout.Validate(); err != nil {
							t.Fatal(err)
						}
						days := int(event.Sub(s.Date).Hours() / 24)
						if days == 0 || days < 0 && Monday(event).Equal(w.Start) {
							t.Fatalf("days %v, event %v: ride on %v", p.Days, event, s.Date)
						}
						if (days == 1 || days == 2) && (s.Kind != Endurance || s.Workout.Duration() > time.Hour) {
							t.Fatalf("days %v: %s %d days before the event", p.Days, s.Workout.Name, days)
						}
					}
					if len(w.Sessions) > 0 && !slices.IsSortedFunc(w.Sessions, func(a, b Session) int { return a.Date.Compare(b.Date) }) {
						t.Fatal("not in order")
					}
				}
			}
		}
	}
}

func TestEventIsChecked(t *testing.T) {
	for _, e := range []Event{{"", "2027-05-09", 0}, {"x", "soon", 0}, {"x", "2027-05-09", -1}, {"x", "2027-05-09", 30}} {
		p := rider()
		p.Event = &e
		if p.Validate() == nil {
			t.Errorf("%+v was accepted", e)
		}
	}
}

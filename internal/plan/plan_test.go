package plan

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

var monday = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)

const (
	mon Day = iota
	tue
	wed
	thu
	fri
	sat
	sun
)

func rider() Profile {
	return Profile{Goal: GoalFTP, MinHours: 6, MaxHours: 8, Days: []Day{tue, wed, thu, sat, sun}, LongDay: sun}
}

func build(t *testing.T, in Input) []Week {
	t.Helper()
	weeks, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	return weeks
}

func TestTypicalWeek(t *testing.T) {
	w := build(t, Input{Profile: rider(), Start: monday, Weeks: 1})[0]
	want := []struct {
		day  time.Weekday
		kind Kind
	}{{time.Tuesday, VO2Max}, {time.Wednesday, Endurance}, {time.Thursday, Threshold}, {time.Saturday, Tempo}, {time.Sunday, LongRide}}
	if len(w.Sessions) != len(want) {
		t.Fatalf("got %d sessions, want %d", len(w.Sessions), len(want))
	}
	for i, s := range w.Sessions {
		if s.Date.Weekday() != want[i].day || s.Kind != want[i].kind {
			t.Errorf("session %d: got %s %s, want %s %s", i, s.Date.Weekday(), s.Kind, want[i].day, want[i].kind)
		}
	}
}

func TestReachesFourByEightInTwoBlocks(t *testing.T) {
	weeks := build(t, Input{Profile: rider(), Start: monday, Weeks: 8})
	if got := weeks[0].Sessions[0].Workout.Name; got != "VO2max 4 x 4 min" {
		t.Errorf("week 1 starts with %q", got)
	}
	if got := weeks[6].Sessions[0].Workout.Name; got != "VO2max 4 x 8 min" {
		t.Errorf("week 7 has %q", got)
	}
}

func TestRecoveryWeekIsEasier(t *testing.T) {
	weeks := build(t, Input{Profile: rider(), Start: monday, Weeks: 4})
	before, rec := weeks[2], weeks[3]
	if !rec.Recovery || rec.Duration() > before.Duration()*7/10 || rec.Load() > before.Load()*0.7 {
		t.Errorf("recovery week %v (load %.0f) is not much easier than %v (load %.0f)", rec.Duration(), rec.Load(), before.Duration(), before.Load())
	}
}

func TestLoadGrowsFromRecentTraining(t *testing.T) {
	const recent = 250
	weeks := build(t, Input{Profile: rider(), Start: monday, Weeks: 3, RecentLoad: recent})
	if limit := recent * firstWeekIncrease; weeks[0].Load() > limit {
		t.Errorf("week 1: load %.0f is above the limit of %.0f", weeks[0].Load(), limit)
	}
	if free := build(t, Input{Profile: rider(), Start: monday, Weeks: 1})[0]; free.Load() <= weeks[0].Load() {
		t.Error("the recent load should have made week 1 smaller")
	}
}

func TestLoadNeverJumps(t *testing.T) {
	for _, recent := range []float64{0, 200, 295, 500} {
		last := 0.0
		for i, w := range build(t, Input{Profile: rider(), Start: monday, Weeks: 12, RecentLoad: recent}) {
			if w.Recovery {
				continue
			}
			if last > 0 && w.Load() > last*weeklyIncrease+0.01 {
				t.Errorf("recent load %.0f, week %d: load goes from %.0f to %.0f", recent, i+1, last, w.Load())
			}
			last = w.Load()
		}
	}
}

func TestSameInputSamePlan(t *testing.T) {
	in := Input{Profile: rider(), Start: monday, Weeks: 12, RecentLoad: 300}
	if !reflect.DeepEqual(build(t, in), build(t, in)) {
		t.Error("the planner must be predictable")
	}
}

// Every set of riding days, long ride day and hours must respect the rules.
func TestRulesHoldForEveryProfile(t *testing.T) {
	checked := 0
	for mask := 1; mask < 1<<7; mask++ {
		var days []Day
		for d := mon; d <= sun; d++ {
			if mask&(1<<d) != 0 {
				days = append(days, d)
			}
		}
		if len(days) < 2 {
			continue
		}
		for _, long := range days {
			for _, hours := range [][2]float64{{2, 2}, {3, 5}, {6, 8}, {9, 12}, {15, 20}} {
				p := Profile{Goal: GoalFTP, MinHours: hours[0], MaxHours: hours[1], Days: days, LongDay: long}
				weeks := build(t, Input{Profile: p, Start: monday, Weeks: 8})
				checkRules(t, p, weeks)
				checked++
			}
		}
	}
	t.Logf("checked %d profiles", checked)
}

func checkRules(t *testing.T, p Profile, weeks []Week) {
	t.Helper()
	bad := func(format string, args ...any) {
		t.Helper()
		t.Errorf("%v long=%v %g-%gh: "+format, append([]any{p.Days, p.LongDay, p.MinHours, p.MaxHours}, args...)...)
	}
	allowed := map[time.Weekday]bool{}
	for _, d := range p.Days {
		allowed[time.Weekday((int(d)+1)%7)] = true
	}
	var lastHard time.Time
	for i, w := range weeks {
		if n := len(w.Sessions); n < 2 || n > maxRidesPerWeek {
			bad("week %d has %d rides", i+1, n)
		}
		// Short plans can need a little more than asked, because rides have a minimum length.
		if limit := time.Duration(p.MaxHours*60+45) * time.Minute; w.Duration() > limit {
			bad("week %d lasts %v", i+1, w.Duration())
		}
		seen := map[time.Weekday]bool{}
		for _, s := range w.Sessions {
			if err := s.Workout.Validate(); err != nil {
				bad("week %d %s: %v", i+1, s.Kind, err)
			}
			if !allowed[s.Date.Weekday()] {
				bad("week %d rides on %s", i+1, s.Date.Weekday())
			}
			if seen[s.Date.Weekday()] {
				bad("week %d has two rides on %s", i+1, s.Date.Weekday())
			}
			seen[s.Date.Weekday()] = true
			if s.Kind.Hard() {
				if !lastHard.IsZero() && s.Date.Sub(lastHard) < 48*time.Hour {
					bad("hard sessions back to back on %s and %s", lastHard.Weekday(), s.Date.Weekday())
				}
				lastHard = s.Date
			}
		}
	}
}

func TestProfileValidation(t *testing.T) {
	for name, change := range map[string]func(*Profile){
		"goal":        func(p *Profile) { p.Goal = "race" },
		"hours":       func(p *Profile) { p.MinHours = 9 },
		"too few":     func(p *Profile) { p.Days = []Day{sun} },
		"long day":    func(p *Profile) { p.LongDay = mon },
		"day repeats": func(p *Profile) { p.Days = append(p.Days, tue) },
	} {
		p := rider()
		change(&p)
		if p.Validate() == nil {
			t.Errorf("%s: a bad profile was accepted", name)
		}
	}
}

func TestDaysAndJSON(t *testing.T) {
	for s, want := range map[string]Day{"tue": tue, "Tuesday": tue, " SUN ": sun, "thurs": thu} {
		if got, err := ParseDay(s); err != nil || got != want {
			t.Errorf("%q: got %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "t", "xyz"} {
		if _, err := ParseDay(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
	b, err := json.Marshal(rider())
	if err != nil {
		t.Fatal(err)
	}
	var back Profile
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, rider()) {
		t.Errorf("round trip gave %+v, %v from %s", back, err, b)
	}
}

func TestMonday(t *testing.T) {
	for d := range 7 {
		if got := Monday(monday.AddDate(0, 0, d).Add(20 * time.Hour)); !got.Equal(monday) {
			t.Errorf("day %d: got %v", d, got)
		}
	}
}

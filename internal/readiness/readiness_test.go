package readiness

import (
	"testing"
	"time"
)

var today = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

// history makes n days, newest first in f's argument, with a little variation.
func history(n int, f func(ago int) Day) (out []Day) {
	for i := range n {
		d := f(i)
		d.Date = today.AddDate(0, 0, -i)
		if d.HRV > 0 {
			d.HRV += float64(i%3-1) * 7
		}
		out = append(out, d)
	}
	return out
}

func normal(int) Day { return Day{HRV: 65, RestingHR: 48, Sleep: 7*time.Hour + 30*time.Minute} }

// Every signal that is off has to say so in words.
func TestSignalNotes(t *testing.T) {
	for _, tt := range []struct {
		name string
		now  Day
		want [3]string
	}{
		{"normal", normal(0), [3]string{"64 ms Within your normal 62–68", "48 bpm Your normal is about 48", "7.5 hours Your normal is 7.5"}},
		{"tired", Day{HRV: 50, RestingHR: 54, Sleep: 6 * time.Hour}, [3]string{"49 ms Below your normal 62–68", "54 bpm Above your normal of about 48", "6.0 hours Below your normal of 7.5"}},
		{"short night", Day{HRV: 65, RestingHR: 48, Sleep: 4 * time.Hour}, [3]string{"64 ms Within your normal 62–68", "48 bpm Your normal is about 48", "4.0 hours A short night"}},
	} {
		r := Check(history(70, func(ago int) Day {
			if ago < recent {
				return tt.now
			}
			return normal(ago)
		}), today)
		if len(r.Signals) != len(tt.want) {
			t.Fatalf("%s: %+v", tt.name, r.Signals)
		}
		for i, s := range r.Signals {
			if got := s.Value + " " + s.Unit + " " + s.Note; got != tt.want[i] {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want[i])
			}
		}
	}
}

func TestCheck(t *testing.T) {
	since := func(days int, change func(*Day)) func(int) Day {
		return func(ago int) Day {
			d := normal(ago)
			if ago < days {
				change(&d)
			}
			return d
		}
	}
	for name, tt := range map[string]struct {
		days       []Day
		flags      int
		easy, long bool
		missing    bool
	}{
		"normal":               {history(80, normal), 0, false, false, false},
		"one bad HRV night":    {history(80, since(1, func(d *Day) { d.HRV = 58 })), 0, false, false, false},
		"low HRV this week":    {history(80, since(7, func(d *Day) { d.HRV = 52 })), 1, true, false, false},
		"low HRV for weeks":    {history(80, since(24, func(d *Day) { d.HRV = 50 })), 1, true, true, false},
		"high HRV":             {history(80, since(7, func(d *Day) { d.HRV = 80 })), 0, false, false, false},
		"raised heart rate":    {history(80, since(7, func(d *Day) { d.RestingHR = 54 })), 1, false, false, false},
		"one short night":      {history(80, since(1, func(d *Day) { d.Sleep = 4 * time.Hour })), 1, false, false, false},
		"heart rate and sleep": {history(80, since(7, func(d *Day) { d.RestingHR = 54; d.Sleep = 5 * time.Hour })), 2, true, false, false},
		"new watch":            {history(10, normal), 0, false, false, true},
		"watch left off":       {history(80, since(6, func(d *Day) { *d = Day{} })), 0, false, false, true},
		"nothing":              {nil, 0, false, false, true},
	} {
		r := Check(tt.days, today)
		if r.Flags() != tt.flags || r.Easy != tt.easy || r.Long != tt.long || (r.Missing != "") != tt.missing {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

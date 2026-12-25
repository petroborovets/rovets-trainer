package workout

import (
	"testing"
	"time"
)

func TestDurationCountsRepeats(t *testing.T) {
	if got, want := RoundTripTest().Duration(), 17*time.Minute; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestValidate(t *testing.T) {
	one := func(s Step) Workout {
		return Workout{Name: "x", Blocks: []Block{{Repeat: 1, Steps: []Step{s}}}}
	}
	ok := Step{Duration: time.Minute, Target: Target{50, 60}}
	tests := []struct {
		name  string
		w     Workout
		valid bool
	}{
		{"test workout", RoundTripTest(), true},
		{"simple", one(ok), true},
		{"ramp down", one(Step{Duration: time.Minute, Target: Target{70, 50}, Ramp: true}), true},
		{"no name", Workout{Blocks: one(ok).Blocks}, false},
		{"no blocks", Workout{Name: "x"}, false},
		{"no steps", Workout{Name: "x", Blocks: []Block{{Repeat: 1}}}, false},
		{"zero repeat", Workout{Name: "x", Blocks: []Block{{Steps: []Step{ok}}}}, false},
		{"zero duration", one(Step{Target: Target{50, 60}}), false},
		{"part seconds", one(Step{Duration: 1500 * time.Millisecond, Target: Target{50, 60}}), false},
		{"reversed range", one(Step{Duration: time.Minute, Target: Target{70, 50}}), false},
		{"far too hard", one(Step{Duration: time.Minute, Target: Target{100, 900}}), false},
	}
	for _, tt := range tests {
		if err := tt.w.Validate(); (err == nil) != tt.valid {
			t.Errorf("%s: valid=%v, got error %v", tt.name, tt.valid, err)
		}
	}
}

func TestLoad(t *testing.T) {
	hour := Workout{Name: "x", Blocks: []Block{{Repeat: 2, Steps: []Step{{Duration: 30 * time.Minute, Target: Target{100, 100}}}}}}
	if got := hour.Load(); got < 99.99 || got > 100.01 {
		t.Errorf("an hour at FTP should be 100, got %v", got)
	}
	// intervals.icu calculated 12 for this one.
	if got := RoundTripTest().Load(); got < 10 || got > 13 {
		t.Errorf("test workout: got %v", got)
	}
}

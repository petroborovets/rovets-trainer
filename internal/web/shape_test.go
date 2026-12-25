package web

import (
	"math"
	"testing"
	"time"

	"rovets-trainer/internal/workout"
)

func TestDrawShape(t *testing.T) {
	w := workout.Workout{Blocks: []workout.Block{
		{Repeat: 1, Steps: []workout.Step{{Duration: 10 * time.Minute, Target: workout.Target{Low: 50, High: 70}, Ramp: true}}},
		{Name: "Main set", Repeat: 2, Steps: []workout.Step{
			{Duration: 4 * time.Minute, Target: workout.Target{Low: 106, High: 110}},
			{Duration: time.Minute, Target: workout.Target{Low: 50, High: 50}},
		}},
	}}
	s := drawShape(w, 200, 60, 200)
	if len(s.Bars) != 5 {
		t.Fatalf("got %d bars, want 5", len(s.Bars))
	}
	if math.Abs(s.FTPLine-10) > 0.01 {
		t.Errorf("FTP line at %v, want 10", s.FTPLine)
	}
	if got := s.Bars[0].Points; got != "0.0,60 0.0,35.0 98.0,25.0 98.0,60" {
		t.Errorf("warm-up drawn as %s", got)
	}
	if b := s.Bars[1]; b.Zone != 5 || b.Tip.Target != "4 min at 106–110% (212–220 W)" || b.Tip.Part != "Main set, 1 of 2" || b.Tip.Effort != "VO2max" || b.Tip.When != "10:00 to 14:00 into the ride" {
		t.Errorf("interval: %+v", b)
	}
	if b := s.Bars[2]; b.Zone != 1 || b.Tip.Target != "1 min at 50% (100 W)" {
		t.Errorf("rest: %+v", b)
	}
	if got := clock(65*time.Minute + 30*time.Second); got != "1:05:30" {
		t.Errorf("clock: %s", got)
	}
}

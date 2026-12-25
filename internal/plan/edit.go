package plan

import (
	"fmt"
	"slices"
	"time"

	"rovets-trainer/internal/workout"
)

// whys explain a session whose purpose the rider changed.
var whys = map[Kind]string{
	Endurance: "Easy on purpose, so the hard days can be hard. Slower is fine, faster isn't.",
	LongRide:  "Builds endurance and the ability to hold power when tired.",
	Tempo:     "Steady, controlled work that adds fitness without a hard day's fatigue.",
	Threshold: "Lifts the power you can hold for a long time.",
	VO2Max:    "Raises your aerobic ceiling. Hard but repeatable: finish the last interval at the same power as the first.",
}

// Edited returns the session with new steps, and a kind, name and reason that
// fit them.
func (s Session) Edited(blocks []workout.Block) Session {
	s.Workout = workout.Workout{Blocks: blocks}
	k := kindOf(blocks)
	if k == Endurance && s.Kind == LongRide {
		k = LongRide
	}
	if k != s.Kind {
		s.Kind, s.Why = k, whys[k]
	}
	s.Workout.Name = title(k, s.Workout)
	return s
}

// Easy returns the session as a steady easy ride of at most an hour.
func (s Session) Easy() Session {
	length := min(s.Workout.Duration(), time.Hour).Truncate(minute)
	s.Kind, s.Why, s.Workout = Endurance, whys[Endurance], steady(Endurance, length)
	return s
}

// kindOf judges a workout by its hardest steady step.
func kindOf(blocks []workout.Block) Kind {
	top := 0
	for _, b := range blocks {
		for _, s := range b.Steps {
			if !s.Ramp {
				top = max(top, (s.Target.Low+s.Target.High)/2)
			}
		}
	}
	switch {
	case top > 102:
		return VO2Max
	case top > 90:
		return Threshold
	case top > 75:
		return Tempo
	default:
		return Endurance
	}
}

func title(k Kind, w workout.Workout) string {
	for _, b := range w.Blocks {
		if b.Repeat > 1 && k != Endurance && k != LongRide {
			d := b.Steps[0].Duration
			if d%minute == 0 {
				return fmt.Sprintf("%s %d x %d min", k, b.Repeat, d/minute)
			}
			return fmt.Sprintf("%s %d x %d s", k, b.Repeat, d/time.Second)
		}
	}
	return fmt.Sprintf("%s %d min", k, w.Duration().Round(minute)/minute)
}

// Feels is how hard each kind of session should feel, from 1 to 10.
var Feels = map[Kind]int{Endurance: 3, LongRide: 4, Tempo: 5, Threshold: 7, VO2Max: 8}

// Repeats changes the number of intervals by n, and takes the time from the
// easy riding after them or gives it back. It reports false if it can't.
func (s Session) Repeats(n int) (Session, bool) {
	blocks := slices.Clone(s.Workout.Blocks)
	main := slices.IndexFunc(blocks, func(b workout.Block) bool { return b.Repeat > 1 })
	if main < 0 || blocks[main].Repeat+n < 2 || blocks[main].Repeat+n > 8 {
		return s, false
	}
	var each time.Duration
	for _, st := range blocks[main].Steps {
		each += st.Duration
	}
	blocks[main].Repeat += n
	if i := main + 1; i < len(blocks) && blocks[i].Repeat == 1 && len(blocks[i].Steps) == 1 && !blocks[i].Steps[0].Ramp {
		if left := blocks[i].Steps[0].Duration - each*time.Duration(n); left >= 5*minute {
			step := blocks[i].Steps[0]
			step.Duration = left
			blocks[i].Steps = []workout.Step{step}
		}
	}
	return s.Edited(blocks), true
}

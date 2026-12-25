// Package workout describes structured cycling workouts.
//
// It has no network or database code, so the planning engine can build on it
// and be tested on its own. Targets are percentages of FTP, never watts, so a
// workout stays correct when the rider's FTP changes.
package workout

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Target is a power range in percent of FTP. Low == High is an exact target.
type Target struct {
	Low, High int
}

// Step is one continuous effort.
type Step struct {
	Duration time.Duration
	Target   Target
	// Ramp moves gradually from Low to High instead of holding the range.
	Ramp bool
}

// Block is a group of steps done Repeat times.
type Block struct {
	Name   string
	Repeat int
	Steps  []Step
}

// Workout is a complete session.
type Workout struct {
	Name   string
	Blocks []Block
}

// Duration is the total length, with repeats included.
func (w Workout) Duration() time.Duration {
	var total time.Duration
	for _, b := range w.Blocks {
		for _, s := range b.Steps {
			total += s.Duration * time.Duration(b.Repeat)
		}
	}
	return total
}

// Load estimates training load: 100 is one hour at FTP. Like intervals.icu, it
// weighs power by its fourth power, so intervals count for more than a steady
// ride with the same average.
func (w Workout) Load() float64 {
	var hours, fourth float64
	for _, b := range w.Blocks {
		for _, s := range b.Steps {
			lo, hi := float64(s.Target.Low)/100, float64(s.Target.High)/100
			p := math.Pow((lo+hi)/2, 4)
			if s.Ramp { // the average of x^4 between lo and hi
				p = (lo*lo*lo*lo + lo*lo*lo*hi + lo*lo*hi*hi + lo*hi*hi*hi + hi*hi*hi*hi) / 5
			}
			h := s.Duration.Hours() * float64(b.Repeat)
			hours += h
			fourth += h * p
		}
	}
	if hours == 0 {
		return 0
	}
	return hours * math.Sqrt(fourth/hours) * 100
}

// Validate rejects workouts that make no sense on a bike, so a bug or a bad
// suggestion can never reach the device.
func (w Workout) Validate() error {
	if strings.TrimSpace(w.Name) == "" {
		return errors.New("workout has no name")
	}
	if len(w.Blocks) == 0 {
		return errors.New("workout has no blocks")
	}
	for i, b := range w.Blocks {
		if b.Repeat < 1 {
			return fmt.Errorf("block %d: repeat must be at least 1", i+1)
		}
		if len(b.Steps) == 0 {
			return fmt.Errorf("block %d: no steps", i+1)
		}
		for j, s := range b.Steps {
			switch {
			case s.Duration < time.Second || s.Duration%time.Second != 0:
				return fmt.Errorf("block %d step %d: duration must be whole seconds", i+1, j+1)
			case s.Target.Low < 20 || s.Target.High > 250:
				return fmt.Errorf("block %d step %d: target must be 20-250%% of FTP", i+1, j+1)
			case s.Target.Low > s.Target.High && !s.Ramp:
				return fmt.Errorf("block %d step %d: low target is above high target", i+1, j+1)
			}
		}
	}
	return nil
}

// RoundTripTest is a short, easy session used to check that workouts reach the
// device. It uses every feature the planner needs: a ramp, repeats, a range and
// an exact target.
func RoundTripTest() Workout {
	return Workout{
		Name: "Trainer sync test",
		Blocks: []Block{
			{Name: "Warmup", Repeat: 1, Steps: []Step{
				{Duration: 5 * time.Minute, Target: Target{45, 65}, Ramp: true},
			}},
			{Name: "Main set", Repeat: 3, Steps: []Step{
				{Duration: 90 * time.Second, Target: Target{80, 85}},
				{Duration: 90 * time.Second, Target: Target{55, 55}},
			}},
			{Name: "Cooldown", Repeat: 1, Steps: []Step{
				{Duration: 3 * time.Minute, Target: Target{50, 50}},
			}},
		},
	}
}

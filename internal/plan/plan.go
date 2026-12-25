// Package plan builds cycling training plans from fixed rules.
//
// It has no network, database or clock: the same input always gives the same
// plan, which keeps it testable and lets it work without any AI service.
package plan

import (
	"fmt"
	"slices"
	"time"

	"rovets-trainer/internal/workout"
)

// Kind is the purpose of a session.
type Kind string

const (
	Endurance Kind = "Endurance"
	LongRide  Kind = "Long ride"
	Tempo     Kind = "Tempo"
	Threshold Kind = "Threshold"
	VO2Max    Kind = "VO2max"
)

// Hard reports whether a session needs an easier day after it.
func (k Kind) Hard() bool { return k == Threshold || k == VO2Max }

// Session is one planned ride.
type Session struct {
	Date    time.Time
	Kind    Kind
	Workout workout.Workout
	Why     string
}

// Week is seven days from a Monday.
type Week struct {
	Start    time.Time
	Recovery bool
	Phase    Phase
	Sessions []Session
}

// Duration is the total riding time.
func (w Week) Duration() (d time.Duration) {
	for _, s := range w.Sessions {
		d += s.Workout.Duration()
	}
	return d
}

// Load is the total estimated training load.
func (w Week) Load() (l float64) {
	for _, s := range w.Sessions {
		l += s.Workout.Load()
	}
	return l
}

// Input is everything the planner needs to know.
type Input struct {
	Profile Profile
	// Start is any day in the first planned week.
	Start time.Time
	Weeks int
	// Skip is how many weeks of the same plan came before Start.
	Skip int
	// RecentLoad is the average weekly load of the last month, 0 if unknown.
	RecentLoad float64
}

// Build makes the plan.
func Build(in Input) ([]Week, error) {
	if err := in.Profile.Validate(); err != nil {
		return nil, err
	}
	if in.Skip < 0 || in.Weeks < 1 || in.Weeks > 52 {
		return nil, fmt.Errorf("cannot plan %d weeks, choose 1 to 52", in.Weeks)
	}
	usual := (in.Profile.MinHours + in.Profile.MaxHours) / 2 * 60
	limit := in.RecentLoad * firstWeekIncrease
	start := Monday(in.Start)

	var event *time.Time
	if in.Profile.Event != nil {
		day, err := in.Profile.Event.On(start.Location())
		if err != nil {
			return nil, err
		}
		event = &day
	}
	all := phases(start.AddDate(0, 0, -7*in.Skip), event, in.Skip+in.Weeks)

	var weeks []Week
	for i, wp := range all[in.Skip:] {
		target := min(usual*wp.volume, in.Profile.MaxHours*60)

		// Ride less, not easier, when the week would be too big a jump.
		w := buildWeek(in.Profile, start.AddDate(0, 0, 7*i), target, wp)
		for m := target; limit > 0 && w.Load() > limit && m > usual*0.5; m -= 10 {
			w = buildWeek(in.Profile, w.Start, m, wp)
		}
		if wp.phase == General || wp.phase == Specific {
			limit = w.Load() * weeklyIncrease
		}
		if event != nil {
			w.clear(*event)
		}
		weeks = append(weeks, w)
	}
	return weeks, nil
}

func buildWeek(p Profile, start time.Time, minutes float64, wp weekPlan) Week {
	recovery := wp.phase == Recovery
	tapering := wp.phase == Taper || wp.phase == EventWeek
	hard := hardDays(p)
	if recovery {
		hard = hard[:1]
	}
	// A taper keeps the usual number of rides and makes them shorter.
	forDays, shortest := minutes, shortestRide
	if tapering {
		forDays, shortest = (p.MinHours+p.MaxHours)/2*60, shortestTaperRide
	}
	easy := easyDays(p, hard, forDays)

	w := Week{Start: start, Recovery: recovery, Phase: wp.phase}
	add := func(d Day, k Kind, wk workout.Workout, why string) {
		w.Sessions = append(w.Sessions, Session{Date: start.AddDate(0, 0, int(d)), Kind: k, Workout: wk, Why: why})
	}

	left := time.Duration(minutes) * time.Minute
	hardLength := min(hardSessionLength, left/time.Duration(len(hard)+len(easy)+1)*11/10)
	for i, d := range hard {
		var wk workout.Workout
		if i == 0 {
			why := "Raises your aerobic ceiling. Hard but repeatable: finish the last interval at the same power as the first."
			if recovery {
				why = "Keeps the intensity in an easier week, with less of it."
			}
			if tapering {
				why = "Keeps you sharp while the total drops, so you arrive fresh."
			}
			wk = intervals(VO2Max, pick(vo2maxLevels, wp.level), hardLength)
			add(d, VO2Max, wk, why)
		} else {
			wk = intervals(Threshold, pick(thresholdLevels, wp.level), hardLength)
			add(d, Threshold, wk, "Lifts the power you can hold for a long time.")
		}
		left -= wk.Duration()
	}

	// Share the remaining time: the long ride gets the most, and an easy day
	// between two hard ones the least.
	weight := func(d Day) float64 {
		if slices.Contains(hard, d-1) && slices.Contains(hard, d+1) {
			return 1
		}
		return 1.5
	}
	long := 2.0
	if wp.phase == Specific && p.Event != nil && p.Event.long() {
		long = specificLongRide
	}
	total := long
	for _, d := range easy {
		total += weight(d)
	}
	share := func(weight float64) time.Duration {
		return max(shortest, (time.Duration(float64(left)*weight/total) + 5*minute/2).Truncate(5*minute))
	}

	tempoDone := recovery || tapering
	for _, d := range easy {
		length := share(weight(d))
		if !tempoDone && length >= 75*minute && !nextTo(d, hard) {
			tempoDone = true
			add(d, Tempo, intervals(Tempo, pick(tempoLevels, wp.inBlock), length), "Steady, controlled work that adds fitness without a hard day's fatigue.")
			continue
		}
		add(d, Endurance, steady(Endurance, length), "Easy on purpose, so the hard days can be hard. Slower is fine, faster isn't.")
	}
	add(p.LongDay, LongRide, steady(LongRide, share(long)), "Builds endurance and the ability to hold power when tired.")

	slices.SortFunc(w.Sessions, func(a, b Session) int { return a.Date.Compare(b.Date) })
	return w
}

// hardDays picks one or two days for hard sessions. It depends only on the
// profile, never on the week, so hard days can't end up back to back when one
// week follows another.
func hardDays(p Profile) []Day {
	free := freeDays(p)

	// Use the two days that leave the most recovery around the long ride and
	// each other, if the usual week has room for three rides.
	var hard []Day
	best := 0
	if rideCount(p, (p.MinHours+p.MaxHours)/2*60) >= 3 {
		for i, a := range free {
			for _, b := range free[i+1:] {
				between, toLong := gap(a, b), min(gap(a, p.LongDay), gap(b, p.LongDay))
				if score := 10*min(between, toLong) + between; between >= 2 && score > best {
					best, hard = score, []Day{a, b}
				}
			}
		}
	}
	if hard != nil {
		return hard
	}

	// Otherwise one hard day, as far from the long ride as possible.
	return []Day{slices.MaxFunc(free, func(a, b Day) int { return gap(a, p.LongDay) - gap(b, p.LongDay) })}
}

// easyDays picks the other riding days, apart from the long ride.
func easyDays(p Profile, hard []Day, minutes float64) []Day {
	easy := slices.DeleteFunc(freeDays(p), func(d Day) bool { return slices.Contains(hard, d) })

	// Too many days for the hours: rest first on the day after the long ride.
	slices.SortFunc(easy, func(a, b Day) int { return after(p.LongDay, a) - after(p.LongDay, b) })
	if extra := len(easy) + len(hard) + 1 - rideCount(p, minutes); extra > 0 {
		easy = easy[min(extra, len(easy)):]
	}
	slices.Sort(easy)
	return easy
}

// freeDays are the riding days without the long ride, in order.
func freeDays(p Profile) []Day {
	free := slices.DeleteFunc(slices.Clone(p.Days), func(d Day) bool { return d == p.LongDay })
	slices.Sort(free)
	return free
}

func rideCount(p Profile, minutes float64) int {
	return min(len(p.Days), maxRidesPerWeek, max(2, int(minutes)/minutesPerRide))
}

// after counts the days from a forward to b.
func after(a, b Day) int { return int(b-a+7) % 7 }

// gap is the shortest distance between two days, across weeks.
func gap(a, b Day) int { return min(after(a, b), after(b, a)) }

func nextTo(d Day, days []Day) bool {
	return slices.ContainsFunc(days, func(o Day) bool { return gap(d, o) <= 1 })
}

func pick(levels []set, level int) set { return levels[min(level, len(levels)-1)] }

func intervals(k Kind, s set, length time.Duration) workout.Workout {
	w := workout.Workout{
		Name: fmt.Sprintf("%s %d x %d min", k, s.repeat, s.work/minute),
		Blocks: []workout.Block{
			{Name: "Warmup", Repeat: 1, Steps: []workout.Step{{Duration: warmup, Target: workout.Target{Low: 45, High: 75}, Ramp: true}}},
			{Name: "Main set", Repeat: s.repeat, Steps: []workout.Step{{Duration: s.work, Target: s.target}, {Duration: s.rest, Target: easyTarget}}},
		},
	}
	if fill := (length - w.Duration() - cooldown).Truncate(minute); fill >= 5*minute {
		w.Blocks = append(w.Blocks, workout.Block{Name: "Endurance", Repeat: 1, Steps: []workout.Step{{Duration: fill, Target: enduranceTarget}}})
	}
	w.Blocks = append(w.Blocks, workout.Block{Name: "Cooldown", Repeat: 1, Steps: []workout.Step{{Duration: cooldown, Target: workout.Target{Low: 60, High: 45}, Ramp: true}}})
	return w
}

func steady(k Kind, length time.Duration) workout.Workout {
	return workout.Workout{
		Name:   fmt.Sprintf("%s %d min", k, length/minute),
		Blocks: []workout.Block{{Name: "Endurance", Repeat: 1, Steps: []workout.Step{{Duration: length, Target: enduranceTarget}}}},
	}
}

// Monday returns the start of the week that contains t.
func Monday(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d-(int(t.Weekday())+6)%7, 0, 0, 0, 0, t.Location())
}

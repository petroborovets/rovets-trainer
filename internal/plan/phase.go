package plan

import (
	"errors"
	"math"
	"strings"
	"time"
)

// Event is the day the rider wants to be at their best.
type Event struct {
	Name string `json:"name"`
	Date string `json:"date"` // like 2027-05-09
	// Hours is roughly how long it takes, 0 if unknown.
	Hours float64 `json:"hours,omitempty"`
}

// On returns the day of the event.
func (e Event) On(loc *time.Location) (time.Time, error) {
	return time.ParseInLocation(time.DateOnly, e.Date, loc)
}

func (e Event) validate() error {
	if strings.TrimSpace(e.Name) == "" || len(e.Name) > 80 {
		return errors.New("give your event a name of up to 80 characters")
	}
	if _, err := e.On(time.UTC); err != nil {
		return errors.New("choose the date of your event")
	}
	if !(e.Hours >= 0 && e.Hours <= 24) {
		return errors.New("the event can take up to 24 hours")
	}
	return nil
}

// long reports whether endurance decides the event. Most rides people train
// for are long, so that is assumed when the length is unknown.
func (e Event) long() bool { return e.Hours == 0 || e.Hours >= 2.5 }

// Phase is the purpose of a week.
type Phase string

const (
	General   Phase = "General training"
	Specific  Phase = "Event preparation"
	Recovery  Phase = "Recovery week"
	Taper     Phase = "Taper"
	EventWeek Phase = "Event week"
)

const (
	taperWeeks    = 2 // the last one is the event week
	specificWeeks = 8 // before the taper
)

// weekPlan is what a week should look like, before any sessions are chosen.
type weekPlan struct {
	phase   Phase
	level   int // how far the intervals have progressed
	inBlock int
	volume  float64
}

// weeksTo counts the weeks from a Monday to the week of the event.
func weeksTo(monday, event time.Time) int {
	return int(math.Round(Monday(event).Sub(monday).Hours() / 24 / 7))
}

// phases lays out n weeks from the first Monday of the whole plan. Without an
// event, every fourth week is a recovery week. With one, the weeks are counted
// back from the event, so that three building weeks lead into the taper.
func phases(start time.Time, event *time.Time, n int) []weekPlan {
	var out []weekPlan
	level, loads := 0, 0
	for i := range n {
		kind := General
		if loads == weeksPerBlock-1 {
			kind = Recovery
		}
		if event != nil {
			switch to := weeksTo(start.AddDate(0, 0, 7*i), *event); {
			case to == 0:
				kind = EventWeek
			case to == -1:
				kind = Recovery
			case to > 0 && to < taperWeeks:
				kind = Taper
			case to >= taperWeeks && (to-taperWeeks)%weeksPerBlock == weeksPerBlock-1:
				kind = Recovery
			case to >= taperWeeks && to < taperWeeks+specificWeeks:
				kind = Specific
			case to >= taperWeeks:
				kind = General
			}
		}
		switch kind {
		case Recovery:
			out = append(out, weekPlan{kind, max(0, level-3), weeksPerBlock - 1, volume[weeksPerBlock-1]})
			// Each block starts one step above where the previous one started,
			// so two blocks lead to the 4 x 8 minute session.
			level, loads = max(0, level-1), 0
		case Taper:
			out = append(out, weekPlan{kind, max(0, level-3), 0, taperVolume})
		case EventWeek:
			out = append(out, weekPlan{kind, 0, 0, eventVolume})
			loads = 0
		default:
			out = append(out, weekPlan{kind, level, loads, volume[loads]})
			level, loads = level+1, loads+1
		}
	}
	return out
}

// PhaseOf returns the phase of a week that leads up to an event, or "" for a
// week after it.
func PhaseOf(monday, event time.Time) Phase {
	if weeksTo(monday, event) < 0 {
		return ""
	}
	return phases(monday, &event, 1)[0].phase
}

// Starts returns the first Monday of the event preparation and of the taper.
func Starts(event time.Time) (specific, taper time.Time) {
	m := Monday(event)
	return m.AddDate(0, 0, -7*(taperWeeks+specificWeeks-1)), m.AddDate(0, 0, -7*(taperWeeks-1))
}

// clear removes what would tire the rider just before the event, and the rides
// on the day itself and later that week.
func (w *Week) clear(event time.Time) {
	var keep []Session
	for _, s := range w.Sessions {
		days := int(math.Round(event.Sub(s.Date).Hours() / 24))
		switch {
		case days <= 0 && weeksTo(w.Start, event) == 0:
			continue
		case days == 1:
			s = s.Easy()
			s.Workout = steady(Endurance, min(s.Workout.Duration(), 40*minute))
			s.Why = "Loosens your legs for tomorrow. Skip it if you'd rather rest or have to travel."
		case days == 2 && (s.Kind != Endurance || s.Workout.Duration() > time.Hour):
			s = s.Easy()
		}
		keep = append(keep, s)
	}
	w.Sessions = keep
}

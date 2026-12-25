package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/readiness"
	"rovets-trainer/internal/store"
)

// effortSeen remembers the last ride whose rating already changed the plan.
const effortSeen = "effort_seen"

const (
	effortDays = 14 // how far back ratings count
	adjustDays = 14 // how far ahead a rating changes the plan
)

// Daily is today's advice.
type Daily struct {
	readiness.Result
	// Today is today's demanding session, when it should be made easy.
	Today *store.Session
	// Week counts the demanding sessions of the next 7 days, when recovery has
	// been low for so long that all of them should be easy.
	Week int
	// Effort is -1 to make coming intervals easier, 1 for harder, 0 for neither.
	Effort     int
	EffortText string
}

// Daily works out today's advice from data that was already fetched.
func (a *App) Daily(l Live) (Daily, error) {
	today := a.today()
	var days []readiness.Day
	for _, w := range l.Wellness {
		date, err := time.ParseInLocation(time.DateOnly, w.Date, today.Location())
		if err != nil {
			continue
		}
		d := readiness.Day{Date: date}
		if w.HRV != nil {
			d.HRV = *w.HRV
		}
		if w.RestingHR != nil {
			d.RestingHR = float64(*w.RestingHR)
		}
		if w.SleepSecs != nil {
			d.Sleep = time.Duration(*w.SleepSecs) * time.Second
		}
		days = append(days, d)
	}
	out := Daily{Result: readiness.Check(days, today)}

	saved, err := a.Store.From(today.AddDate(0, 0, -effortDays))
	if err != nil {
		return out, err
	}
	rides := map[int]intervals.Activity{}
	for _, r := range l.Activities {
		if r.PairedEventID != nil {
			rides[*r.PairedEventID] = r
		}
	}
	for _, s := range a.demanding(saved, 7) {
		_, ridden := rides[s.EventID]
		if ridden && s.EventID != 0 {
			continue
		}
		if out.Long {
			out.Week++
		}
		if out.Easy && s.Date.Equal(today) {
			out.Today = &s
		}
	}

	seen, err := a.Store.Setting(effortSeen)
	if err != nil {
		return out, err
	}
	out.Effort, out.EffortText = effort(saved, rides, seen, out.Flags() == 0 && out.Missing == "")
	if out.Effort != 0 && len(a.adjustable(saved, out.Effort)) == 0 {
		out.Effort, out.EffortText = 0, ""
	}
	return out, nil
}

// effort compares how the last three rated rides felt with how they should.
func effort(saved []store.Session, rides map[int]intervals.Activity, seen string, fresh bool) (int, string) {
	var hard, light, rated int
	for i := len(saved) - 1; i >= 0 && rated < 3; i-- {
		s := saved[i]
		r, ok := rides[s.EventID]
		if !ok || s.EventID == 0 || r.RPE == nil || s.Date.Format(time.DateOnly) <= seen {
			continue
		}
		rated++
		switch off := *r.RPE - plan.Feels[s.Kind]; {
		case off >= 2:
			hard++
		case off <= -2 && demanding(s.Kind):
			light++
		}
	}
	switch {
	case hard >= 2:
		return -1, fmt.Sprintf("%d of your last %d rated rides felt much harder than planned.", hard, rated)
	case light >= 2 && fresh:
		return 1, fmt.Sprintf("%d of your last %d rated rides felt much easier than planned, and you are well recovered.", light, rated)
	}
	return 0, ""
}

// EaseWeek makes every demanding session of the next 7 days easy. It returns
// how many it changed.
func (a *App) EaseWeek(ctx context.Context) (int, error) {
	saved, err := a.Saved()
	if err != nil {
		return 0, err
	}
	var changed []store.Session
	for _, s := range a.demanding(saved, 7) {
		s.Session = s.Easy()
		changed = append(changed, s)
	}
	return a.changeEach(ctx, changed)
}

// AdjustEffort adds or takes away one interval in the coming hard sessions.
func (a *App) AdjustEffort(ctx context.Context) (int, error) {
	l, err := a.Live(ctx, a.today())
	if err != nil {
		return 0, err
	}
	d, err := a.Daily(l)
	if err != nil || d.Effort == 0 {
		return 0, err
	}
	saved, err := a.Saved()
	if err != nil {
		return 0, err
	}
	n, err := a.changeEach(ctx, a.adjustable(saved, d.Effort))
	if n > 0 {
		// These ratings are used up. Only newer rides count from here.
		err = errors.Join(err, a.Store.SetSetting(effortSeen, a.today().Format(time.DateOnly)))
	}
	return n, err
}

// changeEach changes sessions one by one, so that one the rider edited on the
// calendar doesn't stop the others.
func (a *App) changeEach(ctx context.Context, sessions []store.Session) (n int, err error) {
	for _, s := range sessions {
		if e := a.change(ctx, s); e != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", s.Date.Format("Monday"), e))
			continue
		}
		n++
	}
	return n, err
}

func (a *App) adjustable(saved []store.Session, by int) (out []store.Session) {
	for _, s := range a.demanding(saved, adjustDays) {
		// Today's session may already be under way.
		if !s.Kind.Hard() || s.Recovery || !s.Date.After(a.today()) {
			continue
		}
		if x, ok := s.Repeats(by); ok {
			s.Session = x
			out = append(out, s)
		}
	}
	return out
}

// demanding returns the sessions above endurance in the next days, from today.
func (a *App) demanding(saved []store.Session, days int) (out []store.Session) {
	end := a.today().AddDate(0, 0, days)
	for _, s := range saved {
		if demanding(s.Kind) && s.State != store.Skipped && !s.Date.Before(a.today()) && s.Date.Before(end) {
			out = append(out, s)
		}
	}
	return out
}

func demanding(k plan.Kind) bool { return k.Hard() || k == plan.Tempo }

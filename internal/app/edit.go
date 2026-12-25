package app

import (
	"context"
	"errors"
	"time"

	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/publish"
	"rovets-trainer/internal/store"
	"rovets-trainer/internal/workout"
)

// ErrNotEditable means a session is gone, past, or was left out.
var ErrNotEditable = errors.New("this workout can't be changed any more")

// Session returns a session that can still be changed, and its week.
func (a *App) Session(id int64) (store.Session, []store.Session, error) {
	saved, err := a.Saved()
	if err != nil {
		return store.Session{}, nil, err
	}
	for _, s := range saved {
		if s.ID != id {
			continue
		}
		if s.State == store.Skipped || s.Date.Before(a.today()) {
			break
		}
		var week []store.Session
		for _, o := range saved {
			if o.WeekStart.Equal(s.WeekStart) {
				week = append(week, o)
			}
		}
		return s, week, nil
	}
	return store.Session{}, nil, ErrNotEditable
}

// Move puts a session on another day of its week, and swaps it with the
// session that is already there.
func (a *App) Move(ctx context.Context, id int64, to time.Time) error {
	s, week, err := a.Session(id)
	if err != nil {
		return err
	}
	if to.Before(a.today()) || !plan.Monday(to).Equal(s.WeekStart) {
		return errors.New("choose a day from today on, in the same week")
	}
	if to.Equal(s.Date) {
		return nil
	}
	change := []store.Session{s}
	for _, o := range week {
		if o.Date.Equal(to) {
			if o.State == store.Skipped {
				return errors.New("that day already has your own workout")
			}
			o.Date = s.Date
			change = append(change, o)
		}
	}
	change[0].Date = to
	return a.change(ctx, change...)
}

// Edit gives a session new steps.
func (a *App) Edit(ctx context.Context, id int64, blocks []workout.Block) error {
	s, _, err := a.Session(id)
	if err != nil {
		return err
	}
	s.Session = s.Edited(blocks)
	return a.change(ctx, s)
}

// MakeEasy turns a session into an easy ride of at most an hour.
func (a *App) MakeEasy(ctx context.Context, id int64) error {
	s, _, err := a.Session(id)
	if err != nil {
		return err
	}
	s.Session = s.Easy()
	return a.change(ctx, s)
}

// Remove takes a session out of the plan and off the calendar.
func (a *App) Remove(ctx context.Context, id int64) error {
	s, _, err := a.Session(id)
	if err != nil {
		return err
	}
	cal, err := a.calendar(s)
	if err != nil {
		return err
	}
	return publish.Remove(ctx, cal, a.Store, s)
}

func (a *App) change(ctx context.Context, sessions ...store.Session) error {
	cal, err := a.calendar(sessions...)
	if err != nil {
		return err
	}
	return publish.Change(ctx, cal, a.Store, a.Now(), sessions...)
}

// calendar is only needed for sent sessions, so the rest can change offline.
func (a *App) calendar(sessions ...store.Session) (publish.Calendar, error) {
	for _, s := range sessions {
		if s.State == store.Sent {
			return a.API()
		}
	}
	return nil, nil
}

// HardInARow reports whether two hard sessions follow each other around a day.
func (a *App) HardInARow(day time.Time) bool {
	saved, err := a.Saved()
	if err != nil {
		return false
	}
	hard := map[string]bool{}
	for _, s := range saved {
		if s.Kind.Hard() && s.State != store.Skipped {
			hard[s.Date.Format(time.DateOnly)] = true
		}
	}
	on := func(n int) bool { return hard[day.AddDate(0, 0, n).Format(time.DateOnly)] }
	return on(0) && (on(-1) || on(1))
}

func (a *App) today() time.Time {
	y, m, d := a.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, a.Now().Location())
}

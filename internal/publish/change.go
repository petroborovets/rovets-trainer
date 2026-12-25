package publish

import (
	"context"
	"errors"
	"fmt"
	"time"

	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/store"
)

// ErrChangedOnCalendar protects edits the rider made on the calendar.
var ErrChangedOnCalendar = errors.New("you changed or removed this workout on your intervals.icu calendar, so please make further changes there")

// Change saves new versions of stored sessions. The ones already sent are
// updated on the calendar too: all of them, or none. cal is only used for those.
func Change(ctx context.Context, cal Calendar, st *store.Store, now time.Time, sessions ...store.Session) error {
	for _, s := range sessions {
		if err := s.Workout.Validate(); err != nil {
			return err
		}
	}
	before := make([]intervals.Event, len(sessions))
	for i, s := range sessions {
		if s.State == store.Sent {
			e, err := current(ctx, cal, s)
			if err != nil {
				return err
			}
			before[i] = e
		}
	}
	undo := func(n int, err error) error {
		for i := range n {
			if sessions[i].State != store.Sent {
				continue
			}
			if _, e := cal.UpdateEvent(ctx, before[i]); e != nil {
				err = errors.Join(err, fmt.Errorf("\"%s\" could not be put back, please check your intervals.icu calendar: %w", before[i].Name, e))
			}
		}
		return err
	}
	for i := range sessions {
		s := &sessions[i]
		if s.State != store.Sent {
			continue
		}
		want := entry(*s)
		want.ID, want.Indoor = s.EventID, before[i].Indoor
		got, err := cal.UpdateEvent(ctx, want)
		if err != nil {
			// The change may have arrived even though the reply did not.
			return undo(i+1, err)
		}
		if secs := int(s.Workout.Duration().Seconds()); got.MovingSecs != secs {
			return undo(i+1, fmt.Errorf("intervals.icu read \"%s\" as %d seconds instead of %d, so nothing was changed", s.Workout.Name, got.MovingSecs, secs))
		}
		s.Fingerprint = Fingerprint(got)
	}
	if err := st.Save(now, sessions...); err != nil {
		return undo(len(sessions), err)
	}
	return nil
}

// Remove takes a session out of the plan, and off the calendar if it was sent.
func Remove(ctx context.Context, cal Calendar, st *store.Store, s store.Session) error {
	if s.State == store.Sent {
		if _, err := current(ctx, cal, s); err != nil {
			return err
		}
		if err := cal.DeleteEvent(ctx, s.EventID); err != nil {
			return err
		}
	}
	return st.Delete(s.ID)
}

// current returns the calendar entry of a sent session, if it is still as sent.
// Moves stay within a week, so that is where an untouched entry must be.
func current(ctx context.Context, cal Calendar, s store.Session) (intervals.Event, error) {
	events, err := cal.PlannedWorkouts(ctx, s.WeekStart, s.WeekStart.AddDate(0, 0, 6))
	if err != nil {
		return intervals.Event{}, err
	}
	for _, e := range events {
		if e.ID == s.EventID && Fingerprint(e) == s.Fingerprint {
			return e, nil
		}
	}
	return intervals.Event{}, ErrChangedOnCalendar
}

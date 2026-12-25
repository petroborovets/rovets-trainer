package app

import (
	"context"
	"errors"
	"time"

	"rovets-trainer/internal/publish"
	"rovets-trainer/internal/store"
)

// Clear removes the whole plan, and takes the workouts that are still to come
// off the calendar. It returns the ones it left there, because the rider
// changed them or has ridden them today. If the calendar can't be reached,
// what is left of the plan stays, so that clearing can be tried again.
func (a *App) Clear(ctx context.Context) (left []store.Session, err error) {
	saved, err := a.Saved()
	if err != nil {
		return nil, err
	}
	var sent []store.Session
	for _, s := range saved {
		if s.State == store.Sent && !s.Date.Before(a.today()) {
			sent = append(sent, s)
		}
	}
	if len(sent) > 0 {
		api, err := a.API()
		if err != nil {
			return nil, err
		}
		rides, err := api.Activities(ctx, a.today(), a.Now())
		if err != nil {
			return nil, err
		}
		ridden := map[int]bool{}
		for _, r := range rides {
			if r.PairedEventID != nil {
				ridden[*r.PairedEventID] = true
			}
		}
		for _, s := range sent {
			if ridden[s.EventID] {
				left = append(left, s)
				continue
			}
			err := publish.Remove(ctx, api, a.Store, s)
			if errors.Is(err, publish.ErrChangedOnCalendar) {
				left = append(left, s)
			} else if err != nil {
				return left, err
			}
		}
	}
	return left, a.Store.Clear()
}

// Extend adds weeks at the end of the plan until it reaches the given number of
// unsent weeks. It never touches the weeks that are already there.
func (a *App) Extend(ctx context.Context, weeks int) error {
	saved, err := a.Saved()
	if err != nil || len(saved) == 0 {
		return err
	}
	var last time.Time
	for _, s := range saved {
		if s.WeekStart.After(last) {
			last = s.WeekStart
		}
	}
	built, err := a.NewPlan(ctx, weeks)
	if err != nil {
		return err
	}
	for len(built) > 0 && !built[0].Start.After(last) {
		built = built[1:]
	}
	return a.Store.Add(built, a.Now())
}

// Package app is what the rider can do, shared by the web pages and the
// command line.
package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"rovets-trainer/internal/config"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/publish"
	"rovets-trainer/internal/readiness"
	"rovets-trainer/internal/secrets"
	"rovets-trainer/internal/store"
)

// App connects the plan on this computer with the rider's calendar.
type App struct {
	Store       *store.Store
	ProfilePath string
	Now         func() time.Time
	Key         func() (string, error)
	SaveKey     func(string) error
	Client      func(key string) *intervals.Client
}

// Open uses the rider's real data on this computer.
func Open() (*App, error) {
	profile, err := config.ProfilePath()
	if err != nil {
		return nil, err
	}
	db, err := config.DatabasePath()
	if err != nil {
		return nil, err
	}
	st, err := store.Open(db)
	if err != nil {
		return nil, err
	}
	return &App{Store: st, ProfilePath: profile, Now: time.Now, Key: secrets.IntervalsKey, SaveKey: secrets.SaveIntervalsKey, Client: intervals.New}, nil
}

// API returns a client with the saved key.
func (a *App) API() (*intervals.Client, error) {
	key, err := a.Key()
	if err != nil {
		return nil, err
	}
	return a.Client(key), nil
}

// Connect checks a new API key and saves it only if it works.
func (a *App) Connect(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("no key entered")
	}
	if _, err := a.Client(key).Athlete(ctx); err != nil {
		return err
	}
	return a.SaveKey(key)
}

// Profile returns the rider's profile, or config.ErrNoProfile.
func (a *App) Profile() (plan.Profile, error) { return config.LoadProfile(a.ProfilePath) }

// SaveProfile checks and saves the profile. It doesn't change the plan.
func (a *App) SaveProfile(p plan.Profile) error { return config.SaveProfile(a.ProfilePath, p) }

// Saved returns the stored plan from this week on.
func (a *App) Saved() ([]store.Session, error) { return a.Store.From(plan.Monday(a.Now())) }

// NewPlan builds a plan without saving it. It starts after the last week that
// was already sent, or next Monday.
func (a *App) NewPlan(ctx context.Context, weeks int) ([]plan.Week, error) {
	p, err := a.Profile()
	if err != nil {
		return nil, err
	}
	saved, err := a.Saved()
	if err != nil {
		return nil, err
	}
	api, err := a.API()
	if err != nil {
		return nil, err
	}
	now := a.Now()
	start := nextMonday(now)
	for _, s := range saved {
		if after := s.WeekStart.AddDate(0, 0, 7); s.State != store.Planned && after.After(start) {
			start = after
		}
	}
	days, err := api.Wellness(ctx, now.AddDate(0, 0, -28), now.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	began, err := a.began(start)
	if err != nil {
		return nil, err
	}
	skip := int(math.Round(start.Sub(began).Hours() / 24 / 7))
	return plan.Build(plan.Input{Profile: p, Start: start, Weeks: weeks, Skip: skip, RecentLoad: weeklyLoad(days)})
}

// Use saves a plan in place of the weeks that have not been sent.
func (a *App) Use(weeks []plan.Week) error {
	if len(weeks) == 0 {
		return nil
	}
	began, err := a.began(weeks[0].Start)
	if err != nil {
		return err
	}
	if err := a.Store.ReplacePlanned(weeks, a.Now()); err != nil {
		return err
	}
	return a.Store.SetSetting(planBegan, began.Format(time.DateOnly))
}

// planBegan remembers the first week of the whole plan, so that the next
// weeks continue from there and don't start again with the easiest intervals.
const planBegan = "plan_began"

// began returns the first Monday of the plan that continues at start. It is a
// new plan if nothing was sent in the two weeks before.
func (a *App) began(start time.Time) (time.Time, error) {
	saved, err := a.Store.From(start.AddDate(0, 0, -14))
	if err != nil {
		return start, err
	}
	v, err := a.Store.Setting(planBegan)
	if err != nil {
		return start, err
	}
	first, err := time.ParseInLocation(time.DateOnly, v, start.Location())
	if err != nil || first.After(start) {
		return start, nil
	}
	for _, s := range saved {
		if s.State == store.Sent && s.Date.Before(start) {
			return first, nil
		}
	}
	return start, nil
}

// SendNextWeek adds the next unsent week to the calendar.
func (a *App) SendNextWeek(ctx context.Context) ([]publish.Result, error) {
	api, err := a.API()
	if err != nil {
		return nil, err
	}
	return publish.NextWeek(ctx, api, a.Store, a.Now())
}

// Live is the current state of the rider's account.
type Live struct {
	Athlete    intervals.Athlete
	Events     []intervals.Event
	Activities []intervals.Activity
	Wellness   []intervals.Wellness
}

// Live fetches everything the plan page needs at the same time.
func (a *App) Live(ctx context.Context, to time.Time) (Live, error) {
	api, err := a.API()
	if err != nil {
		return Live{}, err
	}
	var l Live
	var errs [4]error
	from := plan.Monday(a.Now())
	var wg sync.WaitGroup
	wg.Go(func() { l.Athlete, errs[0] = api.Athlete(ctx) })
	wg.Go(func() { l.Events, errs[1] = api.PlannedWorkouts(ctx, from, to) })
	wg.Go(func() { l.Activities, errs[2] = api.Activities(ctx, a.today().AddDate(0, 0, -effortDays), a.Now()) })
	wg.Go(func() {
		l.Wellness, errs[3] = api.Wellness(ctx, a.today().AddDate(0, 0, -readiness.DaysNeeded), a.today())
	})
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return Live{}, fmt.Errorf("could not read your intervals.icu calendar: %w", err)
		}
	}
	return l, nil
}

// nextMonday is today when today is a Monday.
func nextMonday(now time.Time) time.Time {
	m := plan.Monday(now)
	if now.Weekday() != time.Monday {
		m = m.AddDate(0, 0, 7)
	}
	return m
}

// weeklyLoad averages four weeks of daily load.
func weeklyLoad(days []intervals.Wellness) float64 {
	var total float64
	for _, d := range days {
		if d.Load != nil {
			total += *d.Load
		}
	}
	return total / 4
}

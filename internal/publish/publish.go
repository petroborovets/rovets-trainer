// Package publish puts planned sessions on the rider's calendar.
package publish

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/store"
)

// IDPrefix marks calendar entries made from the plan.
const IDPrefix = "trainer-plan-"

// daysEarly is how long before its Monday a week can be sent. Sending later
// leaves room to adapt the plan to how training is going.
const daysEarly = 7

// Calendar is the part of intervals.icu needed here.
type Calendar interface {
	PlannedWorkouts(ctx context.Context, from, to time.Time) ([]intervals.Event, error)
	CreateEvents(ctx context.Context, e []intervals.Event) ([]intervals.Event, error)
	UpdateEvent(ctx context.Context, e intervals.Event) (intervals.Event, error)
	DeleteEvent(ctx context.Context, id int) error
}

// ErrNothingToSend means every stored session was already handled.
var ErrNothingToSend = errors.New("everything in the plan has been sent already")

// Outcome says what happened to one session.
type Outcome string

const (
	Added   Outcome = "added"
	Already Outcome = "already there"
	LeftOut Outcome = "left out"
)

// Result is the outcome for one session, with the reason when it was left out.
type Result struct {
	Date    time.Time
	Name    string
	Outcome Outcome
	Reason  string
}

// Pending is the next week that has not been sent.
type Pending struct {
	Start    time.Time
	Opens    time.Time // the first moment it can be sent
	Sessions []store.Session
}

// Next returns the next unsent week, or ErrNothingToSend.
func Next(st *store.Store, now time.Time) (Pending, error) {
	all, err := st.From(now)
	if err != nil {
		return Pending{}, err
	}
	var p Pending
	for _, s := range all {
		if s.State == store.Planned && (len(p.Sessions) == 0 || s.WeekStart.Equal(p.Start)) {
			p.Start, p.Sessions = s.WeekStart, append(p.Sessions, s)
		}
	}
	if len(p.Sessions) == 0 {
		return p, ErrNothingToSend
	}
	p.Opens = p.Start.AddDate(0, 0, -daysEarly)
	return p, nil
}

// NextWeek adds the next unsent week to the calendar. It only ever adds
// entries: sent sessions and the rider's own workouts are never changed. The
// results are valid even when there is an error.
func NextWeek(ctx context.Context, cal Calendar, st *store.Store, now time.Time) ([]Result, error) {
	week, err := Next(st, now)
	if err != nil {
		return nil, err
	}
	start := week.Start
	if now.Before(week.Opens) {
		return nil, fmt.Errorf("the week from %s can be sent from %s on, so it can still be adapted", start.Format("2 January"), week.Opens.Format("Monday 2 January"))
	}

	events, err := cal.PlannedWorkouts(ctx, start, start.AddDate(0, 0, 6))
	if err != nil {
		return nil, err
	}
	// An entry that belongs to a sent session can't belong to another one too,
	// even if it was moved and its mark still names the old day.
	stored, err := st.From(start)
	if err != nil {
		return nil, err
	}
	known := map[int]bool{}
	for _, s := range stored {
		known[s.EventID] = true
	}
	ours, theirs := map[string]intervals.Event{}, map[string]string{}
	for _, e := range events {
		if strings.HasPrefix(e.ExternalID, IDPrefix) {
			if !known[e.ID] {
				ours[e.ExternalID] = e
			}
		} else if len(e.Start) >= len(time.DateOnly) {
			theirs[e.Start[:len(time.DateOnly)]] = e.Name
		}
	}

	var results []Result
	report := func(s store.Session, o Outcome, reason string) {
		results = append(results, Result{s.Date, s.Workout.Name, o, reason})
	}
	var send []store.Session
	var batch []intervals.Event
	for _, s := range week.Sessions {
		// Already there if an earlier run was interrupted before we noted it.
		if e, ok := ours[externalID(s)]; ok {
			if err := st.MarkSent(s.ID, e.ID, Fingerprint(e), now); err != nil {
				return results, err
			}
			report(s, Already, "")
			continue
		}
		if name, ok := theirs[s.Date.Format(time.DateOnly)]; ok {
			if err := st.MarkSkipped(s.ID, now); err != nil {
				return results, err
			}
			report(s, LeftOut, fmt.Sprintf("you already have \"%s\" that day", name))
			continue
		}
		if err := s.Workout.Validate(); err != nil {
			return results, fmt.Errorf("%s: %w", s.Workout.Name, err)
		}
		send, batch = append(send, s), append(batch, entry(s))
	}
	if len(batch) == 0 {
		return results, nil
	}

	saved, err := cal.CreateEvents(ctx, batch)
	if err != nil {
		return results, fmt.Errorf("%w (send again to continue)", err)
	}
	created := map[string]intervals.Event{}
	for _, e := range saved {
		created[e.ExternalID] = e
	}
	var problems []error
	for _, s := range send {
		e, ok := created[externalID(s)]
		if !ok {
			problems = append(problems, fmt.Errorf("intervals.icu did not confirm \"%s\", please send again", s.Workout.Name))
			continue
		}
		// A different length means the steps were misread. Take it back rather
		// than let a wrong workout reach the bike.
		if want := int(s.Workout.Duration().Seconds()); e.MovingSecs != want {
			problems = append(problems, fmt.Errorf("intervals.icu read \"%s\" as %d seconds instead of %d, so it was removed", s.Workout.Name, e.MovingSecs, want), cal.DeleteEvent(ctx, e.ID))
			continue
		}
		if err := st.MarkSent(s.ID, e.ID, Fingerprint(e), now); err != nil {
			return results, err
		}
		report(s, Added, "")
	}
	return results, errors.Join(problems...)
}

func externalID(s store.Session) string { return IDPrefix + s.Date.Format(time.DateOnly) }

func entry(s store.Session) intervals.Event {
	return intervals.Event{
		ExternalID:  externalID(s),
		Category:    "WORKOUT",
		Type:        "Ride",
		Start:       s.Date.Format(time.DateOnly) + "T00:00:00",
		Name:        s.Workout.Name,
		Description: s.Why + "\n\n" + intervals.WorkoutText(s.Workout),
	}
}

// Fingerprint identifies the parts of a calendar entry that a rider can edit.
func Fingerprint(e intervals.Event) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q %q %q %d", e.Start, e.Name, e.Description, e.MovingSecs)))
}

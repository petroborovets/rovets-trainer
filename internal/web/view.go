package web

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/publish"
	"rovets-trainer/internal/store"
)

// planView is everything the plan page shows.
type planView struct {
	OnlyHere bool // nothing of this plan was sent
	Hours    string
	FTP      int
	Offline  string
	Next     *nextView
	Zones    []string
	Weeks    []weekView
	Event    *eventView
	Daily    *dailyView
}

type eventView struct {
	Name, Date, In, Road string
}

// showEvent adds an event that is still to come: its place in the calendar,
// the phase of every week, and the road towards it.
func (v *planView) showEvent(p plan.Profile, now time.Time) {
	if p.Event == nil {
		return
	}
	day, err := p.Event.On(now.Location())
	if err != nil || day.Before(startOfDay(now)) {
		return
	}
	days := int(math.Round(day.Sub(startOfDay(now)).Hours() / 24))
	e := &eventView{Name: p.Event.Name, Date: day.Format("Monday 2 January 2006")}
	switch {
	case days == 0:
		e.In = "today"
	case days == 1:
		e.In = "tomorrow"
	case days < 14:
		e.In = fmt.Sprintf("in %d days", days)
	default:
		e.In = fmt.Sprintf("in %d weeks", (days+3)/7)
	}
	specific, taper := plan.Starts(day)
	switch {
	case now.Before(specific):
		e.Road = fmt.Sprintf("General training first, event preparation from %s, taper from %s.", specific.Format("2 January"), taper.Format("2 January"))
	case now.Before(taper):
		e.Road = fmt.Sprintf("Event preparation now, taper from %s.", taper.Format("2 January"))
	default:
		e.Road = "Taper: less riding, so that you arrive fresh."
	}
	v.Event = e
	for i := range v.Weeks {
		w := &v.Weeks[i]
		if w.Planned {
			w.Phase = string(plan.PhaseOf(w.start, day))
		}
		if n := int(math.Round(day.Sub(w.start).Hours() / 24)); n >= 0 && n < 7 {
			w.Days[n].Cards = append(w.Days[n].Cards, card{Own: true, Name: e.Name, Status: status{"★", "Your event", "good"}})
		}
	}
}

type dailyView struct {
	app.Daily
	Title string
	Class string
}

// daily returns nothing when the advice could not be worked out.
func daily(a *app.App, l app.Live) *dailyView {
	d, err := a.Daily(l)
	if err != nil {
		return nil
	}
	v := &dailyView{Daily: d}
	switch n := d.Flags(); {
	case d.Long:
		v.Title, v.Class = "Recovery has been low for two weeks or more", "bad"
	case d.Easy:
		v.Title, v.Class = "Below your normal: keep today easy", "bad"
	case d.Missing != "" && len(d.Signals) == 0:
		v.Title = "Not enough health data yet"
	case n > 0:
		v.Title = "Mostly normal, one thing to watch"
	case d.Missing != "":
		v.Title = "No warning signs, but HRV is missing"
	default:
		v.Title, v.Class = "Recovered as usual", "good"
	}
	return v
}

type nextView struct {
	Week  string // the Monday, sent back so that a double click can't send two weeks
	Label string
	Ready bool
	Opens string
}

type weekView struct {
	start    time.Time
	Phase    string
	Label    string
	Current  bool
	Recovery bool
	Total    string
	Load     int
	Planned  bool // has sessions from the plan, so an empty day is a rest day
	Days     [7]dayView
}

type dayView struct {
	Name  string
	Date  string
	Today bool
	Cards []card
}

type card struct {
	ID     string
	Edit   int64 // the session to change, 0 if it can't be
	Own    bool  // the rider's own workout, not from the plan
	Kind   string
	Name   string
	When   string
	Length string
	Load   int
	Why    string
	Small  shape
	Large  shape
	Steps  []stepView
	Status status
}

type stepView struct {
	Part, Length, Target string
	Zone                 int
}

// status is always an icon and words, so it never depends on colour alone.
type status struct {
	Icon, Text, Class string
}

var (
	stPlanned = status{"○", "Planned", ""}
	stSent    = status{"✓", "On intervals.icu", ""}
	stLater   = status{"◷", "On intervals.icu, Garmin gets it later", ""}
	stWaiting = status{"◷", "On its way to Garmin", ""}
	stGarmin  = status{"✓", "Sent to Garmin", "good"}
	stFailed  = status{"!", "Garmin upload failed", "bad"}
	stLeftOut = status{"–", "Left out, you had your own", "off"}
	stRemoved = status{"–", "Removed or moved away by you", "off"}
	stEdited  = status{"✎", "Edited by you", ""}
	stMissed  = status{"–", "No ride matched", "off"}
)

// savedView shows the stored plan together with the live calendar. Live is nil
// when the calendar could not be read.
func savedView(saved []store.Session, live *app.Live, now time.Time) []weekView {
	b := newBuilder(now)
	events := map[int]intervals.Event{}
	rides := map[int]intervals.Activity{}
	if live != nil {
		b.ftp = live.Athlete.CyclingFTP()
		for _, e := range live.Events {
			events[e.ID] = e
		}
		for _, a := range live.Activities {
			if a.PairedEventID != nil {
				rides[*a.PairedEventID] = a
			}
		}
	}
	for _, s := range saved {
		b.week(s.WeekStart, s.Recovery)
	}
	for _, s := range saved {
		day, st, counts := s.Date, stPlanned, true
		switch s.State {
		case store.Skipped:
			st, counts = stLeftOut, false
		case store.Sent:
			st = stSent
			if live == nil {
				break
			}
			e, ok := events[s.EventID]
			if !ok {
				st, counts = stRemoved, false
				break
			}
			delete(events, s.EventID)
			st = sentStatus(s, e, live.Athlete.LastUpload, now)
			if moved, err := time.ParseInLocation(time.DateOnly, strings.SplitN(e.Start, "T", 2)[0], now.Location()); err == nil && !moved.Equal(s.Date) && b.has(moved) {
				day = moved
				st = status{"✎", "Moved by you from " + s.Date.Format("Mon"), ""}
			}
			if a, ok := rides[e.ID]; ok {
				st = status{"✓", "Done", "good"}
				if a.RPE != nil {
					st.Text += fmt.Sprintf(", effort %d of 10", *a.RPE)
				}
			}
		}
		c := b.card(s.Session, st)
		if !s.Date.Before(startOfDay(now)) && (st == stPlanned || st == stSent || st == stLater || st == stWaiting || st == stGarmin || st == stFailed) {
			c.Edit = s.ID
		}
		b.add(day, c, s.Session, counts)
	}
	// What is left on the calendar are the rider's own workouts.
	own := make([]intervals.Event, 0, len(events))
	for _, e := range events {
		own = append(own, e)
	}
	slices.SortFunc(own, func(x, y intervals.Event) int { return x.ID - y.ID })
	for _, e := range own {
		day, err := time.ParseInLocation(time.DateOnly, strings.SplitN(e.Start, "T", 2)[0], now.Location())
		if err != nil {
			continue
		}
		c := card{Own: true, Name: e.Name, Status: status{"", "Your own workout", ""}}
		if strings.HasPrefix(e.ExternalID, "trainer-sync-test-") {
			c.Status.Text = "Connection test"
		}
		if e.MovingSecs > 0 {
			c.Length = length(time.Duration(e.MovingSecs) * time.Second)
		}
		b.week(plan.Monday(day), false)
		b.add(day, c, plan.Session{}, false)
	}
	return b.done()
}

func sentStatus(s store.Session, e intervals.Event, lastUpload string, now time.Time) status {
	u := intervals.UploadOf(e, lastUpload, now)
	switch {
	case u.State == intervals.UploadFailed:
		return stFailed
	case s.Fingerprint != "" && publish.Fingerprint(e) != s.Fingerprint:
		return stEdited
	case s.Date.Before(startOfDay(now)):
		return stMissed
	case u.State == intervals.Uploaded:
		return stGarmin
	case u.State == intervals.UploadLater:
		return stLater
	case u.State == intervals.UploadWaiting:
		return stWaiting
	default:
		return stSent
	}
}

func nextWeek(st *store.Store, now time.Time) (*nextView, error) {
	p, err := publish.Next(st, now)
	if errors.Is(err, publish.ErrNothingToSend) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &nextView{
		Week:  p.Start.Format(time.DateOnly),
		Label: p.Start.Format("2 January"),
		Ready: !now.Before(p.Opens),
		Opens: p.Opens.Format("Monday 2 January"),
	}, nil
}

// builder collects sessions into calendar weeks.
type builder struct {
	now   time.Time
	ftp   int
	weeks map[string]*weekView
	total map[string]time.Duration
	load  map[string]float64
}

func newBuilder(now time.Time) *builder {
	return &builder{now: now, weeks: map[string]*weekView{}, total: map[string]time.Duration{}, load: map[string]float64{}}
}

func (b *builder) week(start time.Time, recovery bool) {
	key := start.Format(time.DateOnly)
	if w, ok := b.weeks[key]; ok {
		w.Recovery = w.Recovery || recovery
		return
	}
	end := start.AddDate(0, 0, 6)
	w := &weekView{
		start:    start,
		Label:    start.Format("2 Jan") + " – " + end.Format("2 Jan"),
		Current:  plan.Monday(b.now).Equal(start),
		Recovery: recovery,
	}
	for i := range w.Days {
		d := start.AddDate(0, 0, i)
		w.Days[i] = dayView{Name: d.Format("Mon"), Date: d.Format("2 Jan"), Today: d.Equal(startOfDay(b.now))}
	}
	b.weeks[key] = w
}

func (b *builder) has(day time.Time) bool {
	return b.weeks[plan.Monday(day).Format(time.DateOnly)] != nil
}

func (b *builder) add(day time.Time, c card, s plan.Session, counts bool) {
	key := plan.Monday(day).Format(time.DateOnly)
	d := &b.weeks[key].Days[(int(day.Weekday())+6)%7]
	d.Cards = append(d.Cards, c)
	if counts {
		b.total[key] += s.Workout.Duration()
		b.load[key] += s.Workout.Load()
	}
}

func (b *builder) card(s plan.Session, st status) card {
	c := card{
		ID:     "s" + s.Date.Format("20060102"),
		Kind:   string(s.Kind),
		Name:   s.Workout.Name,
		When:   s.Date.Format("Monday 2 January"),
		Length: length(s.Workout.Duration()),
		Load:   int(s.Workout.Load() + 0.5),
		Why:    s.Why,
		Small:  drawShape(s.Workout, 280, 64, b.ftp),
		Large:  drawShape(s.Workout, 640, 160, b.ftp),
		Status: st,
	}
	for _, bl := range s.Workout.Blocks {
		for i, x := range bl.Steps {
			v := stepView{Length: length(x.Duration), Target: target(x, b.ftp), Zone: zone((x.Target.Low + x.Target.High) / 2)}
			if i == 0 {
				v.Part = bl.Name
				if bl.Repeat > 1 {
					v.Part = fmt.Sprintf("%s, %d times", bl.Name, bl.Repeat)
				}
			}
			c.Steps = append(c.Steps, v)
		}
	}
	return c
}

func (b *builder) done() []weekView {
	keys := make([]string, 0, len(b.weeks))
	for k := range b.weeks {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]weekView, 0, len(keys))
	for _, k := range keys {
		w := b.weeks[k]
		if b.total[k] > 0 {
			w.Total, w.Load, w.Planned = length(b.total[k]), int(b.load[k]+0.5), true
		}
		out = append(out, *w)
	}
	return out
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

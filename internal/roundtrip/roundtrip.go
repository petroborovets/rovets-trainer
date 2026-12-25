// Package roundtrip checks that data flows from Garmin to us and back.
package roundtrip

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/workout"
)

// testPrefix marks the calendar entries this package creates, so that it never
// changes or deletes anything else.
const testPrefix = "trainer-sync-test-"

// anyPrefix matches the test workouts and the workouts from the plan.
const anyPrefix = "trainer-"

// Test runs the round-trip checks and writes plain-language results to Out.
type Test struct {
	API *intervals.Client
	Out io.Writer
	Now time.Time
}

func (t Test) say(format string, args ...any) { fmt.Fprintf(t.Out, format+"\n", args...) }

// Item is one thing that was checked.
type Item struct {
	OK   bool
	Text string
}

// Group is a set of related checks. Note is extra information, if any.
type Group struct {
	Title string
	Items []Item
	Note  string
}

func (g *Group) add(ok bool, good, bad string) {
	if ok {
		g.Items = append(g.Items, Item{true, good})
	} else {
		g.Items = append(g.Items, Item{false, bad})
	}
}

// Check prints the report.
func (t Test) Check(ctx context.Context) error {
	groups, err := t.Report(ctx)
	if err != nil {
		return err
	}
	for i, g := range groups {
		if i > 0 {
			t.say("")
		}
		t.say("%s", g.Title)
		for _, x := range g.Items {
			if x.OK {
				t.say("  OK       %s", x.Text)
			} else {
				t.say("  MISSING  %s", x.Text)
			}
		}
		if g.Note != "" {
			t.say("  NOTE     %s", g.Note)
		}
	}
	return nil
}

// Report checks whether Garmin data is arriving. It only reads.
func (t Test) Report(ctx context.Context) ([]Group, error) {
	a, err := t.API.Athlete(ctx)
	if err != nil {
		return nil, err
	}
	settings := Group{Title: "Garmin settings in intervals.icu"}
	settings.add(a.SyncsActivities, "rides are downloaded", "rides: turn on activity download in the Garmin box in Settings")
	settings.add(a.SyncsWellness, "health data is downloaded", "health data: turn on wellness download in the Garmin box in Settings")
	settings.add(a.UploadsWorkouts, "planned workouts are uploaded", "workouts: turn on \"Upload planned workouts\" in the Garmin box in Settings")
	ftp := a.CyclingFTP()
	settings.add(ftp > 0, fmt.Sprintf("cycling FTP is %d W", ftp), "cycling FTP: set it in Settings, power targets depend on it")

	days, err := t.API.Wellness(ctx, t.Now.AddDate(0, 0, -6), t.Now)
	if err != nil {
		return nil, err
	}
	var hrv, rhr, sleep int
	for _, d := range days {
		if d.HRV != nil {
			hrv++
		}
		if d.RestingHR != nil {
			rhr++
		}
		if d.SleepSecs != nil {
			sleep++
		}
	}
	health := Group{Title: "Health data, last 7 days"}
	health.add(hrv > 0, fmt.Sprintf("HRV on %d days", hrv), "HRV: none received, check that your watch records it overnight")
	health.add(rhr > 0, fmt.Sprintf("resting heart rate on %d days", rhr), "resting heart rate: none received")
	health.add(sleep > 0, fmt.Sprintf("sleep on %d days", sleep), "sleep: none received")

	// Look back a year, so that "it stopped in May" differs from "never worked".
	acts, err := t.API.Activities(ctx, t.Now.AddDate(-1, 0, 0), t.Now)
	if err != nil {
		return nil, err
	}
	recent := Group{Title: "Rides, last 28 days"}
	since := t.Now.AddDate(0, 0, -28).Format(time.DateOnly)
	var rides, garmin, power, rated, hidden int
	var lastGarmin string
	for _, x := range acts {
		if x.Source == "GARMIN_CONNECT" && isRide(x.Type) {
			lastGarmin = max(lastGarmin, x.Start)
		}
		if x.Start < since {
			continue
		}
		// intervals.icu may not pass on Strava data, so those come back empty.
		if x.Source == "STRAVA" || x.Type == "" {
			hidden++
			continue
		}
		if !isRide(x.Type) {
			continue
		}
		rides++
		if x.Source == "GARMIN_CONNECT" {
			garmin++
		}
		if x.AvgWatts != nil {
			power++
		}
		if x.RPE != nil || x.Feel != nil {
			rated++
		}
	}
	noGarmin := "Garmin rides: none received in the last year"
	if len(lastGarmin) >= len(time.DateOnly) {
		noGarmin = "Garmin rides: none recently, the last one was on " + lastGarmin[:len(time.DateOnly)]
	}
	recent.add(garmin > 0, fmt.Sprintf("%d of %d rides came from Garmin", garmin, rides), noGarmin)
	recent.add(power > 0, fmt.Sprintf("%d rides have power", power), "power: no ride has power data")
	recent.add(rated > 0, fmt.Sprintf("%d rides have an effort rating", rated), "effort rating: none found, rate your next ride on the device or in intervals.icu")
	if hidden > 0 {
		recent.Note = fmt.Sprintf("%d activities came from Strava, which doesn't let other apps read them through intervals.icu", hidden)
	}
	return []Group{settings, health, recent}, nil
}

// Send puts the test workout on the calendar, unless it is already there. It
// returns a message for the rider.
func (t Test) Send(ctx context.Context, date time.Time, indoor bool) (string, error) {
	w := workout.RoundTripTest()
	if err := w.Validate(); err != nil {
		return "", err
	}
	id := testPrefix + date.Format(time.DateOnly)
	old, err := t.ownEvents(ctx, id)
	if err != nil {
		return "", err
	}
	if len(old) > 0 {
		return fmt.Sprintf("The test workout is already on your intervals.icu calendar for %s.", date.Format("Monday 2 January")), nil
	}
	created, err := t.API.CreateEvents(ctx, []intervals.Event{{
		ExternalID:  id,
		Category:    "WORKOUT",
		Type:        "Ride",
		Start:       date.Format(time.DateOnly) + "T00:00:00",
		Name:        w.Name,
		Description: intervals.WorkoutText(w),
		Indoor:      indoor,
	}})
	if err != nil {
		return "", err
	}
	if len(created) != 1 {
		return "", fmt.Errorf("intervals.icu confirmed %d workouts instead of 1", len(created))
	}
	saved := created[0]
	// A different length means intervals.icu misread the steps.
	if want := int(w.Duration().Seconds()); saved.MovingSecs != want {
		return "", fmt.Errorf("intervals.icu read the workout as %d seconds instead of %d: the steps were not understood, please remove it", saved.MovingSecs, want)
	}
	return fmt.Sprintf("Added \"%s\" for %s (%d minutes). Sync your device and look for it there.", saved.Name, date.Format("Monday 2 January"), saved.MovingSecs/60), nil
}

// Status reports on the workouts we sent, from the last two weeks and the next two.
func (t Test) Status(ctx context.Context) error {
	events, err := t.ownEvents(ctx, anyPrefix)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		t.say("Nothing has been sent yet.")
		return nil
	}
	acts, err := t.API.Activities(ctx, t.Now.AddDate(0, 0, -14), t.Now)
	if err != nil {
		return err
	}
	a, err := t.API.Athlete(ctx)
	if err != nil {
		return err
	}
	for _, e := range events {
		t.say("%s  %s", strings.TrimSuffix(e.Start, "T00:00:00"), e.Name)
		t.say("  %s", t.uploadText(intervals.UploadOf(e, a.LastUpload, t.Now)))
		done := false
		for _, a := range acts {
			if a.PairedEventID != nil && *a.PairedEventID == e.ID {
				done = true
				t.say("  OK       matched to your ride \"%s\" (%d min, %s)", a.Name, a.MovingSecs/60, a.Device)
				if a.RPE != nil || a.Feel != nil {
					t.say("  OK       your effort rating arrived")
				} else {
					t.say("  MISSING  effort rating: not on this ride")
				}
			}
		}
		if !done && e.Start <= t.Now.Format(time.DateOnly)+"T00:00:00" {
			t.say("  WAITING  no completed ride matched yet")
		}
	}
	return nil
}

// Remove deletes the test workouts and nothing else. It returns how many.
func (t Test) Remove(ctx context.Context) (int, error) {
	events, err := t.ownEvents(ctx, testPrefix)
	if err != nil {
		return 0, err
	}
	for _, e := range events {
		if err := t.API.DeleteEvent(ctx, e.ID); err != nil {
			return 0, err
		}
	}
	return len(events), nil
}

func (t Test) ownEvents(ctx context.Context, prefix string) ([]intervals.Event, error) {
	all, err := t.API.PlannedWorkouts(ctx, t.Now.AddDate(0, 0, -14), t.Now.AddDate(0, 0, 14))
	if err != nil {
		return nil, err
	}
	var mine []intervals.Event
	for _, e := range all {
		if strings.HasPrefix(e.ExternalID, prefix) {
			mine = append(mine, e)
		}
	}
	return mine, nil
}

func (t Test) uploadText(u intervals.Upload) string {
	const at = "15:04 on 2 January"
	switch u.State {
	case intervals.UploadFailed:
		return "PROBLEM  " + u.Problem
	case intervals.UploadLater:
		return "LATER    goes to Garmin about a week before the day"
	case intervals.Uploaded:
		return "OK       uploaded to Garmin at " + u.At.Format(at) + ", with no errors reported"
	case intervals.UploadWaiting:
		if t.Now.Sub(u.Changed) < 5*time.Minute {
			return "WAITING  just changed, check again in a minute"
		}
		return "WAITING  changed at " + u.Changed.Format(at) + ", not uploaded to Garmin since"
	default:
		return "UNKNOWN  no upload errors, but the upload time can't be compared"
	}
}

func isRide(activityType string) bool {
	switch activityType {
	case "Ride", "VirtualRide", "GravelRide", "MountainBikeRide", "TrackRide", "Cyclocross":
		return true
	}
	return false
}

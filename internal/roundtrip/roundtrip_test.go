package roundtrip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/intervals"
)

// fakeAPI is a tiny stand-in for intervals.icu.
type fakeAPI struct {
	athlete, wellness, activities string
	events                        []intervals.Event
	readAsSecs                    int
	deleted                       []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/athlete/0")
	switch {
	case r.Method == "GET" && path == "":
		fmt.Fprint(w, f.athlete)
	case r.Method == "GET" && path == "/wellness":
		fmt.Fprint(w, f.wellness)
	case r.Method == "GET" && path == "/activities":
		fmt.Fprint(w, f.activities)
	case r.Method == "GET" && path == "/events":
		json.NewEncoder(w).Encode(f.events)
	case r.Method == "POST" && path == "/events/bulk":
		var e []intervals.Event
		json.NewDecoder(r.Body).Decode(&e)
		for i := range e {
			e[i].ID, e[i].MovingSecs, e[i].Load = 7+i, f.readAsSecs, 12
		}
		f.events = append(f.events, e...)
		json.NewEncoder(w).Encode(e)
	case r.Method == "DELETE":
		f.deleted = append(f.deleted, path)
		fmt.Fprint(w, "{}")
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, 500)
	}
}

func start(t *testing.T, f *fakeAPI) (Test, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := intervals.New("secret")
	c.BaseURL = srv.URL
	var out bytes.Buffer
	return Test{API: c, Out: &out, Now: time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC)}, &out
}

func wantLines(t *testing.T, out string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains(out, l) {
			t.Errorf("missing %q in:\n%s", l, out)
		}
	}
}

func TestCheckAllWorking(t *testing.T) {
	test, out := start(t, &fakeAPI{
		athlete: `{"icu_garmin_sync_activities":true,"icu_garmin_download_wellness":true,"icu_garmin_upload_workouts":true,
			"sportSettings":[{"types":["Run"],"ftp":300},{"types":["Ride","VirtualRide"],"ftp":250}]}`,
		wellness: `[{"id":"2026-01-14","hrv":60,"restingHR":48,"sleepSecs":27000},{"id":"2026-01-15","hrv":62}]`,
		activities: `[{"start_date_local":"2026-01-14T10:00:00","type":"Ride","source":"GARMIN_CONNECT","icu_weighted_avg_watts":200,"icu_rpe":6},
			{"start_date_local":"2026-01-13T10:00:00","type":"Run","source":"GARMIN_CONNECT"},
			{"start_date_local":"2026-01-12T10:00:00","source":"STRAVA"},
			{"start_date_local":"2025-11-01T10:00:00","type":"Ride","source":"GARMIN_CONNECT"}]`,
	})
	if err := test.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantLines(t, out.String(), "cycling FTP is 250 W", "HRV on 2 days", "sleep on 1 days", "1 of 1 rides came from Garmin",
		"1 rides have power", "1 rides have an effort rating", "1 activities came from Strava")
	if strings.Contains(out.String(), "MISSING") {
		t.Errorf("nothing should be missing:\n%s", out)
	}
}

func TestCheckNothingConnected(t *testing.T) {
	test, out := start(t, &fakeAPI{athlete: `{}`, wellness: `[]`, activities: `[]`})
	if err := test.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "MISSING"); got != 10 {
		t.Errorf("got %d MISSING lines, want 10:\n%s", got, out)
	}
}

func TestCheckSaysWhenGarminStopped(t *testing.T) {
	test, out := start(t, &fakeAPI{athlete: `{}`, wellness: `[]`, activities: `[
		{"start_date_local":"2026-01-14T10:00:00","source":"STRAVA"},
		{"start_date_local":"2025-05-06T19:46:18","type":"Ride","source":"GARMIN_CONNECT"},
		{"start_date_local":"2025-05-04T18:53:52","type":"Ride","source":"GARMIN_CONNECT"}]`})
	if err := test.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantLines(t, out.String(), "none recently, the last one was on 2025-05-06", "1 activities came from Strava")
}

func TestSendThenStatusThenRemove(t *testing.T) {
	api := &fakeAPI{
		athlete:    `{}`,
		readAsSecs: 17 * 60,
		events:     []intervals.Event{{ID: 1, ExternalID: "the-riders-own-workout", Name: "Keep me"}},
		activities: `[{"name":"Morning ride","device_name":"Garmin Edge","moving_time":1020,"paired_event_id":7,"feel":2}]`,
	}
	test, out := start(t, api)
	ctx := context.Background()

	msg, err := test.Send(ctx, test.Now.AddDate(0, 0, 1), true)
	if err != nil {
		t.Fatal(err)
	}
	wantLines(t, msg, "Friday 16 January (17 minutes)")
	if _, err := test.Send(ctx, test.Now.AddDate(0, 0, 1), true); err != nil || len(api.events) != 2 {
		t.Errorf("sending twice must not add a second workout: %v, %d events", err, len(api.events))
	}
	sent := api.events[1]
	if sent.Start != "2026-01-16T00:00:00" || !sent.Indoor || sent.Category != "WORKOUT" || sent.Type != "Ride" {
		t.Errorf("unexpected event: %+v", sent)
	}
	if err := test.Status(ctx); err != nil {
		t.Fatal(err)
	}
	wantLines(t, out.String(), "Morning ride", "your effort rating arrived")
	if strings.Contains(out.String(), "Keep me") {
		t.Error("status must only show test workouts")
	}
	if n, err := test.Remove(ctx); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	if len(api.deleted) != 1 || api.deleted[0] != "/events/7" {
		t.Errorf("deleted %v, want only the test workout", api.deleted)
	}
}

func TestSendReportsMisreadSteps(t *testing.T) {
	test, _ := start(t, &fakeAPI{readAsSecs: 60})
	_, err := test.Send(context.Background(), test.Now, false)
	if err == nil || !strings.Contains(err.Error(), "not understood") {
		t.Fatalf("got %v", err)
	}
}

func TestStatusShowsUploadErrors(t *testing.T) {
	test, out := start(t, &fakeAPI{athlete: `{}`, activities: `[]`, events: []intervals.Event{{
		ID: 7, ExternalID: testPrefix + "2026-01-16", Start: "2026-01-16T00:00:00", Name: "Test",
		PushErrors: []intervals.PushError{{Service: "GARMIN", Message: "internal"}},
	}}})
	if err := test.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantLines(t, out.String(), "PROBLEM  GARMIN: internal")
	if strings.Contains(out.String(), "uploaded to Garmin") {
		t.Error("must not report success next to an error")
	}
}

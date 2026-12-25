package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/fakeintervals"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/secrets"
	"rovets-trainer/internal/store"
)

type rider struct {
	t    *testing.T
	url  string
	fake *fakeintervals.Server
	now  time.Time
	key  string
	quit chan bool
	app  *app.App
	http *http.Client
}

// newRider opens the app for the first time, on Friday 25 December 2026.
func newRider(t *testing.T) *rider {
	t.Helper()
	r := &rider{t: t, now: time.Date(2026, 12, 25, 18, 0, 0, 0, time.Local), quit: make(chan bool, 1)}
	r.fake = &fakeintervals.Server{Now: r.now}
	api := httptest.NewServer(r.fake)
	t.Cleanup(api.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "trainer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := &app.App{
		Store: st, ProfilePath: filepath.Join(t.TempDir(), "profile.json"),
		Now: func() time.Time { return r.now },
		Key: func() (string, error) {
			if r.key == "" {
				return "", secrets.ErrNotSet
			}
			return r.key, nil
		},
		SaveKey: func(k string) error { r.key = k; return nil },
		Client: func(key string) *intervals.Client {
			c := intervals.New(key)
			c.BaseURL = api.URL
			return c
		},
	}
	r.app = a
	srv := httptest.NewServer(New(a, "test", func() { r.quit <- true }).Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	r.url, r.http = srv.URL, &http.Client{Jar: jar}
	return r
}

func (r *rider) read(res *http.Response, err error) string {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		r.t.Fatalf("%s: %s %s", res.Request.URL, res.Status, b)
	}
	return string(b)
}

func (r *rider) open(path string) string {
	r.t.Helper()
	return r.read(r.http.Get(r.url + path))
}

func (r *rider) press(path string, form url.Values) string {
	r.t.Helper()
	return r.read(r.http.PostForm(r.url+path, form))
}

func (r *rider) sees(page string, texts ...string) {
	r.t.Helper()
	for _, s := range texts {
		if !strings.Contains(page, s) {
			r.t.Errorf("missing %q in:\n%s", s, page)
		}
	}
}

func (r *rider) doesNotSee(page string, texts ...string) {
	r.t.Helper()
	for _, s := range texts {
		if strings.Contains(page, s) {
			r.t.Errorf("unexpected %q", s)
		}
	}
}

var myWeek = url.Values{"min": {"6"}, "max": {"8"}, "day": {"tue", "wed", "thu", "sat", "sun"}, "long": {"sun"}}

// ready goes through the first steps and saves a plan.
func ready(t *testing.T) *rider {
	r := newRider(t)
	r.press("/setup", url.Values{"key": {fakeintervals.Key}})
	r.press("/profile", myWeek)
	return r
}

func TestFirstRun(t *testing.T) {
	r := newRider(t)
	r.sees(r.open("/"), "Connect your account")
	r.sees(r.press("/setup", url.Values{"key": {"wrong"}}), "Problem:", "rejected the API key")
	if r.key != "" {
		t.Fatal("a key that doesn't work was saved")
	}
	r.sees(r.press("/setup", url.Values{"key": {" " + fakeintervals.Key + "\n"}}), "Tell us about your week", "Connected.")

	bad := url.Values{"min": {"6"}, "max": {"8"}, "day": {"tue"}, "long": {"sun"}}
	r.sees(r.press("/profile", bad), "Problem:", `value="6"`)
	page := r.press("/profile", myWeek)
	r.sees(page, "<h1>Calendar</h1>", "28 Dec – 3 Jan", "FTP 285 W", "only on this computer", "Clear plan", "Send week of 28 December to Garmin", "Planned", "Rest")
	if len(r.fake.Events) != 0 {
		t.Error("saving a plan must not touch the calendar")
	}
}

func TestSendOnceEvenWhenPressedTwice(t *testing.T) {
	r := ready(t)
	r.fake.Update(func() {
		r.fake.Events = append(r.fake.Events, intervals.Event{ID: 5, Name: "Club <b>ride</b>", Start: "2026-12-30T00:00:00", MovingSecs: 5400})
	})
	week := url.Values{"week": {"2026-12-28"}}
	page := r.press("/send", week)
	r.sees(page, "Week from 28 December is on your intervals.icu calendar", "was left out, because you already have", "Sent to Garmin",
		"Club &lt;b&gt;ride", "1h30", "Your own workout", "You can send the week of 4 January from Monday 28 December")
	r.doesNotSee(page, "Club <b>")
	r.now = r.now.AddDate(0, 0, 3) // week 2 could be sent now
	r.sees(r.press("/send", week), "already been sent", "Send week of 4 January to Garmin")
	if n := len(r.fake.Events); n != 5 {
		t.Errorf("got %d calendar entries, want the club ride and 4 workouts", n)
	}
}

func TestShowsWhatChangedOnTheCalendar(t *testing.T) {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	r.fake.Update(func() {
		e := r.fake.Events
		if len(e) != 5 {
			t.Fatalf("got %d events", len(e))
		}
		effort := 7
		r.fake.Activities = []intervals.Activity{{Type: "Ride", PairedEventID: &e[0].ID, RPE: &effort}}
		e[1].Start = "2027-01-01T00:00:00"
		e[2].Name = "Shorter threshold"
		e[3].PushErrors = []intervals.PushError{{Service: "GARMIN", Message: "internal"}}
		r.fake.Events = e[:4]
	})
	r.sees(r.open("/"), "Done, effort 7 of 10", "Moved by you from Wed", "Edited by you", "Garmin upload failed", "Removed or moved away by you")
}

func TestWorksOffline(t *testing.T) {
	r := ready(t)
	r.fake.Update(func() { r.fake.Down = true })
	r.sees(r.open("/"), "Problem:", "saved on this computer", "28 Dec – 3 Jan")
	r.sees(r.open("/connection"), "Problem:")
	r.sees(r.press("/send", url.Values{"week": {"2026-12-28"}}), "Problem:")
	r.fake.Update(func() { r.fake.Down = false })
	r.sees(r.press("/send", url.Values{"week": {"2026-12-28"}}), "is on your intervals.icu calendar")
	if n := len(r.fake.Events); n != 5 {
		t.Errorf("got %d calendar entries, want 5", n)
	}
}

func TestChangeTrainingUpdatesUnsentWeeks(t *testing.T) {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	r.sees(r.open("/profile"), `value="8"`, `value="tue" aria-label="I can ride on Tuesday" checked`)
	page := r.press("/profile", url.Values{"min": {"4"}, "max": {"5,5"}, "day": {"tue", "thu", "sun"}, "long": {"sun"}})
	r.sees(page, "now match", "4–5.5 hours", "28 Dec – 3 Jan", "4 Jan – 10 Jan")
	if n := r.sessions("2027-01-04", "2027-01-10"); n != 3 {
		t.Errorf("got %d rides in the first unsent week, want 3", n)
	}
	if n := r.sessions("2026-12-28", "2027-01-03"); n != 5 || len(r.fake.Events) != 5 {
		t.Errorf("the sent week changed: %d rides", n)
	}

	r.press(r.id("2027-01-05")+"/remove", nil)
	same := url.Values{"min": {"4"}, "max": {"5.5"}, "day": {"tue", "thu", "sun"}, "long": {"sun"}}
	r.sees(r.press("/profile", same), "Nothing changed")
	if n := r.sessions("2027-01-04", "2027-01-10"); n != 2 {
		t.Errorf("saving the same answers undid an edit: %d rides", n)
	}

	r.fake.Update(func() { r.fake.Down = true })
	r.sees(r.press("/profile", myWeek), "Problem:", "were not saved", `value="8"`)
	r.fake.Update(func() { r.fake.Down = false })
	r.sees(r.open("/profile"), `value="5.5"`)
}

// sessions counts the stored workouts between two days.
func (r *rider) sessions(from, to string) (n int) {
	r.t.Helper()
	saved, err := r.app.Store.From(time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local))
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range saved {
		if d := s.Date.Format(time.DateOnly); d >= from && d <= to {
			n++
		}
	}
	return n
}

func TestOtherPages(t *testing.T) {
	r := ready(t)
	r.sees(r.open("/connection"), "Garmin settings", "Cycling FTP is 285 W", "Missing.")
	r.sees(r.press("/test", nil), "Trainer sync test", "17 minutes")
	r.sees(r.open("/"), "Connection test")
	r.sees(r.press("/test/remove", nil), "Test workout removed.")
	r.sees(r.press("/test/remove", nil), "There was no test workout")
	r.sees(r.open("/rules"), "Training rules", "From a study.", "Coaching practice.")
	r.sees(r.open("/static/style.css"), "--accent")
	r.sees(r.open("/ping"), PingPrefix+"test")
	r.sees(r.press("/quit", nil), "has stopped")
	select {
	case <-r.quit:
	case <-time.After(5 * time.Second):
		t.Error("the app did not stop")
	}
}

func TestOtherWebsitesAreBlocked(t *testing.T) {
	r := ready(t)
	try := func(method, path string, change func(*http.Request)) int {
		req, _ := http.NewRequest(method, r.url+path, nil)
		change(req)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := try("GET", "/", func(q *http.Request) { q.Host = "evil.example:8477" }); got != http.StatusForbidden {
		t.Errorf("another host name got %d", got)
	}
	if got := try("POST", "/send", func(q *http.Request) { q.Header.Set("Sec-Fetch-Site", "cross-site") }); got != http.StatusForbidden {
		t.Errorf("another site pressed a button and got %d", got)
	}
	if got := try("POST", "/quit", func(q *http.Request) { q.Header.Set("Origin", "https://evil.example") }); got != http.StatusForbidden {
		t.Errorf("another origin got %d", got)
	}
	if got := try("GET", "/send", func(*http.Request) {}); got == http.StatusOK {
		t.Error("a link must not send workouts")
	}
}

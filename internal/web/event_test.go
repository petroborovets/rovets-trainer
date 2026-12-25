package web

import (
	"maps"
	"net/url"
	"testing"
	"time"
)

func TestTargetEvent(t *testing.T) {
	r := ready(t)
	f := maps.Clone(myWeek)
	f.Set("event", "Lviv <Hundred>")
	f.Set("event_date", "2026-12-01")
	r.sees(r.press("/profile", f), "Problem:", "in the past", `value="Lviv &lt;Hundred&gt;"`)
	f.Set("event_date", "")
	r.sees(r.press("/profile", f), "Problem:", "Choose the date")
	f.Set("event_date", "2027-05-09")
	f.Set("event_hours", "x")
	r.sees(r.press("/profile", f), "Problem:")
	f.Set("event_hours", "3,5")
	page := r.press("/profile", f)
	r.sees(page, "Lviv &lt;Hundred&gt; in 19 weeks", "event preparation from 1 March, taper from 26 April", "General training", "Recovery week")
	r.sees(r.open("/profile"), `value="2027-05-09"`, `value="3.5"`)

	f.Set("event_date", "2027-01-09")
	r.sees(r.press("/profile", f), "★", "Your event", "Event week", "taper from 28 December", "in 2 weeks")

	f.Del("event")
	f.Del("event_date")
	f.Del("event_hours")
	page = r.press("/profile", f)
	r.sees(page, "Raise FTP")
	r.doesNotSee(page, "Hundred")
}

func TestPlanContinuesInsteadOfStartingAgain(t *testing.T) {
	r := ready(t)
	r.now = time.Date(2026, 12, 28, 8, 0, 0, 0, time.Local)
	for _, w := range []string{"2026-12-28", "2027-01-04"} {
		r.press("/send", url.Values{"week": {w}})
	}
	f := maps.Clone(myWeek)
	f.Set("max", "7.5")
	page := r.press("/profile", f)
	r.sees(page, "11 Jan – 17 Jan", "VO2max 4 x 6 min", "1 Feb – 7 Feb")
	// After a long break it starts from the beginning.
	r.now = time.Date(2027, 3, 1, 8, 0, 0, 0, time.Local)
	r.sees(r.open("/"), "You have no plan")
	r.sees(r.press("/create", nil), "VO2max 4 x 4 min")
}

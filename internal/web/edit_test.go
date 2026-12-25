package web

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// id finds the stored session on a day of the first week (0 is Monday).
func (r *rider) id(date string) string {
	r.t.Helper()
	page := r.open("/")
	i := strings.Index(page, `id="s`+strings.ReplaceAll(date, "-", "")+`"`)
	if i < 0 {
		r.t.Fatalf("no session on %s", date)
	}
	m := regexp.MustCompile(`/session/(\d+)"`).FindStringSubmatch(page[i:])
	if m == nil {
		r.t.Fatalf("session on %s can't be edited", date)
	}
	return "/session/" + m[1]
}

func (r *rider) form(page string) url.Values {
	v := url.Values{}
	for _, m := range regexp.MustCompile(`<input name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		v.Set(m[1], m[2])
	}
	return v
}

func (r *rider) calendar() (out string) {
	r.fake.Update(func() {
		for _, e := range r.fake.Events {
			out += fmt.Sprintf("%s %s %d %s\n", e.Start[:10], e.Name, e.MovingSecs/60, e.ExternalID)
		}
	})
	return out
}

func TestEditPlannedWorksOffline(t *testing.T) {
	r := ready(t)
	id := r.id("2026-12-29")
	r.fake.Update(func() { r.fake.Down = true })
	page := r.open(id)
	r.sees(page, "VO2max 4 x 4 min", "Wednesday 30 December, swap with Endurance", "Friday 1 January<", "Save steps")
	r.doesNotSee(page, "on your intervals.icu calendar")

	f := r.form(page)
	f.Set("repeat1", "3")
	f.Set("min1-0", "0,5")
	r.sees(r.press(id+"/steps", f), "Workout saved.", "VO2max 3 x 30 s")

	f.Set("low1-0", "95")
	f.Set("high1-0", "90")
	r.sees(r.press(id+"/steps", f), "Threshold 3 x 30 s")

	f.Set("min0-0", "abc")
	r.sees(r.press(id+"/steps", f), "Problem:", `value="abc"`)

	r.sees(r.press(id+"/easy", nil), "Tuesday is now an easy ride", "Endurance")
	r.sees(r.press(id+"/remove", nil), "was removed from your plan.")
	r.sees(r.press(id+"/remove", nil), "can&#39;t be changed any more")
}

func TestMoveAndSwap(t *testing.T) {
	r := ready(t)
	id := r.id("2026-12-29")
	r.sees(r.press(id+"/move", url.Values{"day": {"2026-12-30"}}), "Moved to Wednesday 30 December", "two hard days in a row")
	r.sees(r.open(r.id("2026-12-29")), "Endurance")
	r.sees(r.press(id+"/move", url.Values{"day": {"2026-12-28"}}), "Moved to Monday 28 December")
	r.sees(r.press(id+"/move", url.Values{"day": {"2027-01-05"}}), "Problem:", "same week")
}

func TestEditSentWorkout(t *testing.T) {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	id := r.id("2026-12-29")
	r.sees(r.open(id), "This workout is on your intervals.icu calendar")
	page := r.press(id+"/move", url.Values{"day": {"2026-12-30"}})
	r.sees(page, "Moved to Wednesday 30 December, on your intervals.icu calendar too.")
	r.doesNotSee(page, "Moved by you", "Edited by you")
	r.sees(r.calendar(), "2026-12-30 VO2max 4 x 4 min 70 trainer-plan-2026-12-30", "2026-12-29 Endurance")

	page = r.press(id+"/easy", nil)
	r.sees(page, "is now an easy ride, on your intervals.icu calendar too")
	r.doesNotSee(page, "Edited by you")
	r.sees(r.calendar(), "2026-12-30 Endurance 60 min 60")

	r.sees(r.press(id+"/remove", nil), "removed from your plan and your intervals.icu calendar")
	if n := strings.Count(r.calendar(), "\n"); n != 4 {
		t.Errorf("got %d entries, want 4", n)
	}
	r.now = r.now.AddDate(0, 0, 3)
	r.press("/send", url.Values{"week": {"2027-01-04"}})
	if n := strings.Count(r.calendar(), "\n"); n != 9 {
		t.Errorf("got %d entries after week 2, want 9", n)
	}
}

func TestSwapIsAllOrNothing(t *testing.T) {
	for n := 1; n <= 2; n++ {
		r := ready(t)
		r.press("/send", url.Values{"week": {"2026-12-28"}})
		id, before := r.id("2026-12-29"), r.calendar()
		r.fake.Update(func() { r.fake.FailUpdates = n })
		page := r.press(id+"/move", url.Values{"day": {"2026-12-30"}})
		r.sees(page, "Problem:")
		r.doesNotSee(page, "Moved by you", "Edited by you")
		if after := r.calendar(); after != before {
			t.Errorf("update %d failed and left:\n%s", n, after)
		}
	}
}

func TestRidersOwnEditsAreSafe(t *testing.T) {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	id := r.id("2026-12-29")
	r.fake.Update(func() { r.fake.Events[0].Name = "My version" })
	for _, action := range []string{"/easy", "/remove"} {
		r.sees(r.press(id+action, nil), "make further changes there")
	}
	r.sees(r.press(id+"/move", url.Values{"day": {"2026-12-30"}}), "make further changes there")
	r.sees(r.calendar(), "2026-12-29 My version")
}

func TestPastWorkoutsAreFixed(t *testing.T) {
	r := ready(t)
	id := r.id("2026-12-29")
	r.now = time.Date(2026, 12, 30, 9, 0, 0, 0, time.Local)
	r.sees(r.open(id), "can&#39;t be changed any more")
	r.sees(r.press(r.id("2026-12-31")+"/move", url.Values{"day": {"2026-12-29"}}), "from today on")
}

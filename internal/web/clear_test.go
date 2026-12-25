package web

import (
	"net/url"
	"testing"

	"rovets-trainer/internal/intervals"
)

func TestClearUnsentPlanWorksOffline(t *testing.T) {
	r := ready(t)
	r.fake.Update(func() { r.fake.Down = true })
	page := r.press("/clear", nil)
	r.sees(page, "Your plan is cleared", "You have no plan", "Create a 4-week plan")
	r.doesNotSee(page, "28 Dec", "Send week", "Clear plan")
	r.sees(r.press("/create", nil), "Problem:", "You have no plan")
	r.fake.Update(func() { r.fake.Down = false })
	r.sees(r.press("/profile", myWeek), "You have no plan") // saving answers makes no plan by itself
	r.sees(r.press("/create", nil), "28 Dec – 3 Jan")
	r.press(r.id("2026-12-29")+"/remove", nil)
	r.press("/create", nil) // pressed twice
	if n := r.sessions("2026-12-28", "2027-01-03"); n != 4 {
		t.Errorf("a second press replaced the plan: %d rides", n)
	}
}

func TestClearSentPlan(t *testing.T) {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	r.now = r.now.AddDate(0, 0, 5) // Wednesday, ridden already
	r.fake.Update(func() {
		r.fake.Now = r.now
		r.fake.Events = append(r.fake.Events, intervals.Event{ID: 900, Name: "Club ride", Start: "2027-01-01T00:00:00"})
		today := r.fake.Events[1].ID
		r.fake.Activities = []intervals.Activity{{Type: "Ride", PairedEventID: &today}}
		r.fake.Events[2].Name = "My threshold"
		r.fake.Down = true
	})
	r.sees(r.press("/clear", nil), "Problem:", "not fully cleared", "28 Dec – 3 Jan")
	r.fake.Update(func() { r.fake.Down = false })

	page := r.press("/clear", nil)
	r.sees(page, "Your plan is cleared", "Wednesday 30 December", "Thursday 31 December", "You have no plan")
	left := map[string]bool{}
	for _, e := range r.fake.Events {
		left[e.Start[:10]] = true
	}
	// Yesterday, today's ride, the changed workout and the club ride stay.
	if len(r.fake.Events) != 4 || !left["2026-12-29"] || !left["2026-12-30"] || !left["2026-12-31"] || !left["2027-01-01"] {
		t.Errorf("left on the calendar: %v", left)
	}
	r.sees(r.press("/create", nil), "4 Jan – 10 Jan", "VO2max 4 x 4 min")
}

func TestSendingAWeekAddsOneAtTheEnd(t *testing.T) {
	r := ready(t)
	r.press(r.id("2027-01-05")+"/remove", nil)
	r.doesNotSee(r.open("/"), "25 Jan – 31 Jan")
	r.sees(r.press("/send", url.Values{"week": {"2026-12-28"}}), "25 Jan – 31 Jan")
	if n := r.sessions("2027-01-04", "2027-01-10"); n != 4 {
		t.Errorf("extending the plan changed another week: %d rides", n)
	}
}

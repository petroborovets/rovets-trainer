package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/intervals"
)

// feeling sets the fake health data: normal, except for the last days.
func (r *rider) feeling(lowDays int) {
	r.fake.Update(func() {
		r.fake.Now = r.now
		r.fake.Wellness = func(ago int) string {
			hrv, hr := 65+(ago%3-1)*7, 48
			if ago < lowDays {
				hrv, hr = hrv-15, 55
			}
			return fmt.Sprintf(`,"hrv":%d,"restingHR":%d,"sleepSecs":27000`, hrv, hr)
		}
	})
}

func sent(t *testing.T) *rider {
	r := ready(t)
	r.press("/send", url.Values{"week": {"2026-12-28"}})
	r.now = time.Date(2026, 12, 29, 8, 0, 0, 0, time.Local) // VO2max day
	return r
}

func TestDailyAdvice(t *testing.T) {
	r := sent(t)
	page := r.open("/")
	r.sees(page, "Not enough health data yet")
	r.doesNotSee(page, "Make today")

	r.feeling(0)
	page = r.open("/")
	r.sees(page, "Recovered as usual", "Within your normal")
	r.doesNotSee(page, "Make today", "Make the next")

	r.feeling(7)
	page = r.open("/")
	r.sees(page, "keep today easy", "Below your normal", "<b>55</b> bpm", "Above your normal of about 48", "Make today's VO2max easy")
	if !strings.Contains(page, `action="`+r.id("2026-12-29")+`/easy"`) {
		t.Error("the button does not change today's session")
	}
	r.press(r.id("2026-12-29")+"/easy", nil)
	r.doesNotSee(r.open("/"), "Make today")
}

func TestLongLowRecoveryEasesTheWeek(t *testing.T) {
	r := sent(t)
	r.feeling(24)
	r.sees(r.open("/"), "low for two weeks or more", "Make the next 7 days easy", "talk to a doctor")
	r.fake.Update(func() { r.fake.Events[2].Name = "My threshold" })
	r.sees(r.press("/ease-week", nil), "2 workouts made easy", "Thursday: you changed")
	r.sees(r.calendar(), "My threshold", "2026-12-29 Endurance", "2027-01-02 Endurance", "2027-01-03 Long ride")
}

func TestEffortRatings(t *testing.T) {
	rate := func(r *rider, efforts ...int) {
		r.fake.Update(func() {
			r.fake.Activities = nil
			for i, e := range efforts {
				id := r.fake.Events[i].ID
				r.fake.Activities = append(r.fake.Activities, intervals.Activity{Type: "Ride", PairedEventID: &id, RPE: &e})
			}
		})
	}
	r := sent(t)
	r.now = time.Date(2027, 1, 1, 9, 0, 0, 0, time.Local)
	r.feeling(0)

	rate(r, 8, 3, 7)
	r.doesNotSee(r.open("/"), "One interval")
	rate(r, 10, 3, 7)
	r.doesNotSee(r.open("/"), "One interval")

	rate(r, 10, 3, 9)
	r.sees(r.open("/"), "2 of your last 3 rated rides felt much harder", "One interval less")
	page := r.press("/adjust-effort", nil)
	r.sees(page, "workouts adjusted", "VO2max 3 x 5 min")
	r.doesNotSee(page, "One interval less")
	r.sees(r.press("/adjust-effort", nil), "nothing left to change")

	r = sent(t)
	r.now = time.Date(2027, 1, 1, 9, 0, 0, 0, time.Local)
	rate(r, 5, 3, 4)
	r.feeling(7)
	r.doesNotSee(r.open("/"), "One interval more")
	r.feeling(0)
	r.sees(r.open("/"), "One interval more")
	r.sees(r.press("/adjust-effort", nil), "VO2max 5 x 5 min")
}

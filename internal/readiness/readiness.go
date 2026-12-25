// Package readiness compares recent health data with the rider's own normal.
//
// Like the planner, it has no network, database or clock. It gives training
// hints, not medical advice.
package readiness

import (
	"fmt"
	"math"
	"time"
)

// Day is one day of health data. Zero means no reading.
type Day struct {
	Date      time.Time
	HRV       float64 // ms
	RestingHR float64
	Sleep     time.Duration
}

const (
	recent = 7 // days in the rolling average
	// The baseline is long, so that a slow decline can't become the new normal.
	baseline      = 56
	minRecent     = 3
	minBaseline   = 21
	hrvBand       = 0.5 // standard deviations around the average that count as normal
	raisedHR      = 3   // beats above normal
	longLow       = 14  // days of low HRV that call for an easier week
	DaysNeeded    = recent + baseline + longLow
	shortNight    = 5 * time.Hour
	shortNights   = 6 * time.Hour
	lessThanUsual = time.Hour
)

// Signal is one measurement compared with normal.
type Signal struct {
	OK     bool
	Name   string
	Period string // the days it covers
	Value  string
	Unit   string
	Note   string // how it compares, also says so when it is not OK
}

// Result is the outcome for one day.
type Result struct {
	Signals []Signal
	// Missing explains why there is no advice. Empty when there is some.
	Missing string
	// Easy means a hard session is better replaced by an easy one today.
	Easy bool
	// Long means HRV has been low for two weeks or more.
	Long bool
}

// Flags counts the signals that are off.
func (r Result) Flags() (n int) {
	for _, s := range r.Signals {
		if !s.OK {
			n++
		}
	}
	return n
}

// Check judges one day from the days up to and including it.
func Check(days []Day, today time.Time) Result {
	byDay := map[string]Day{}
	for _, d := range days {
		byDay[d.Date.Format(time.DateOnly)] = d
	}
	var r Result

	s, ok := hrv(byDay, today)
	low := ok && !s.OK
	if !ok {
		r.Missing = fmt.Sprintf("HRV needs at least %d readings in the last week and %d in the 8 weeks before it.", minRecent, minBaseline)
	} else {
		r.Signals = append(r.Signals, s)
		r.Long = low
		for i := 1; i < longLow && r.Long; i++ {
			before, ok := hrv(byDay, today.AddDate(0, 0, -i))
			r.Long = ok && !before.OK
		}
	}

	hr := func(d Day) float64 { return d.RestingHR }
	now, usual := values(byDay, today, 0, recent, hr), values(byDay, today, recent, baseline, hr)
	if len(now) >= minRecent && len(usual) >= minBaseline {
		a, b := mean(now), mean(usual)
		s := Signal{a-b < raisedHR, "Resting heart rate", "7-day average", fmt.Sprintf("%.0f", a), "bpm", fmt.Sprintf("Your normal is about %.0f", b)}
		if !s.OK {
			s.Note = fmt.Sprintf("Above your normal of about %.0f", b)
		}
		r.Signals = append(r.Signals, s)
	}

	if s, ok := sleep(byDay, today); ok {
		r.Signals = append(r.Signals, s)
	}
	r.Easy = low || r.Flags() >= 2
	return r
}

// hrv compares the rolling average with the rider's normal range. Only a low
// one is not OK. It uses logarithms, because raw HRV values are skewed.
func hrv(byDay map[string]Day, today time.Time) (Signal, bool) {
	ln := func(d Day) float64 {
		if d.HRV <= 0 {
			return 0
		}
		return math.Log(d.HRV)
	}
	now, usual := values(byDay, today, 0, recent, ln), values(byDay, today, recent, baseline, ln)
	if len(now) < minRecent || len(usual) < minBaseline {
		return Signal{}, false
	}
	avg, m, sd := mean(now), mean(usual), deviation(usual)
	// Compare whole numbers, so that the text always agrees with the advice.
	a, from, to := math.Round(math.Exp(avg)), math.Round(math.Exp(m-hrvBand*sd)), math.Round(math.Exp(m+hrvBand*sd))
	place := "Within"
	switch {
	case a < from:
		place = "Below"
	case a > to:
		place = "Above"
	}
	return Signal{a >= from, "HRV", "7-day average", fmt.Sprintf("%.0f", a), "ms", fmt.Sprintf("%s your normal %.0f–%.0f", place, from, to)}, true
}

func sleep(byDay map[string]Day, today time.Time) (Signal, bool) {
	hours := func(d Day) float64 { return d.Sleep.Hours() }
	nights := values(byDay, today, 0, 3, hours)
	if len(nights) == 0 {
		return Signal{}, false
	}
	if last := byDay[today.Format(time.DateOnly)].Sleep; last > 0 && last < shortNight {
		return Signal{false, "Sleep", "last night", fmt.Sprintf("%.1f", last.Hours()), "hours", "A short night"}, true
	}
	a := mean(nights)
	s := Signal{a >= shortNights.Hours(), "Sleep", "last 3 nights", fmt.Sprintf("%.1f", a), "hours", ""}
	if !s.OK {
		s.Note = "Short nights"
	}
	if usual := values(byDay, today, recent, baseline, hours); len(usual) >= minBaseline {
		b := mean(usual)
		switch {
		case b-a >= lessThanUsual.Hours():
			s.OK, s.Note = false, fmt.Sprintf("Below your normal of %.1f", b)
		case s.OK:
			s.Note = fmt.Sprintf("Your normal is %.1f", b)
		}
	}
	return s, true
}

// values collects readings from n days, ending skip days before today.
func values(byDay map[string]Day, today time.Time, skip, n int, get func(Day) float64) (out []float64) {
	for i := skip; i < skip+n; i++ {
		if v := get(byDay[today.AddDate(0, 0, -i).Format(time.DateOnly)]); v > 0 {
			out = append(out, v)
		}
	}
	return out
}

func mean(v []float64) (m float64) {
	for _, x := range v {
		m += x / float64(len(v))
	}
	return m
}

func deviation(v []float64) float64 {
	m, sum := mean(v), 0.0
	for _, x := range v {
		sum += (x - m) * (x - m)
	}
	return math.Sqrt(sum / float64(len(v)-1))
}

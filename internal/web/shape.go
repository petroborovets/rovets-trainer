package web

import (
	"fmt"
	"strings"
	"time"

	"rovets-trainer/internal/workout"
)

// shape is a drawing of a workout: one bar per step, as wide as the step is
// long and as high as it is hard.
type shape struct {
	Width, Height int
	FTPLine       float64
	Bars          []bar
}

type bar struct {
	Points   string
	X, Width float64 // the column that reacts to the pointer, gap included
	Zone     int
	Tip      tip
}

// tip is the detail shown while pointing at a bar.
type tip struct {
	Part, Effort, Target, When string
	// Center is the middle of the bar in percent of the chart's width. Shift
	// moves the tip left by the same share of its own width, so it always stays
	// within the chart.
	Center, Shift float64
}

const (
	shapeTop = 120 // percent of FTP at the top edge
	barGap   = 2
	tipWidth = 260 // pixels, the same as in plan.html
)

func drawShape(w workout.Workout, width, height, ftp int) shape {
	sh := shape{Width: width, Height: height}
	y := func(percent int) float64 {
		return float64(height) * (1 - float64(min(percent, shapeTop))/shapeTop)
	}
	sh.FTPLine = y(100)

	perSecond := float64(width) / w.Duration().Seconds()
	x := 0.0
	var start time.Duration
	for _, b := range w.Blocks {
		for i := range b.Repeat {
			part := b.Name
			if b.Repeat > 1 {
				part = fmt.Sprintf("%s, %d of %d", b.Name, i+1, b.Repeat)
			}
			for _, s := range b.Steps {
				end := x + s.Duration.Seconds()*perSecond
				left, right := (s.Target.Low+s.Target.High)/2, (s.Target.Low+s.Target.High)/2
				if s.Ramp {
					left, right = s.Target.Low, s.Target.High
				}
				z := zone((left + right) / 2)
				effort, _, _ := strings.Cut(zoneNames[z-1], ",")
				center := (x + end) / 2 / float64(width)
				sh.Bars = append(sh.Bars, bar{
					Points: fmt.Sprintf("%.1f,%d %.1f,%.1f %.1f,%.1f %.1f,%d", x, height, x, y(left), end-barGap, y(right), end-barGap, height),
					X:      x,
					Width:  end - x,
					Zone:   z,
					Tip: tip{
						Part:   part,
						Effort: effort,
						Target: length(s.Duration) + " at " + target(s, ftp),
						When:   clock(start) + " to " + clock(start+s.Duration) + " into the ride",
						Center: center * 100,
						Shift:  -center * tipWidth,
					},
				})
				x = end
				start += s.Duration
			}
		}
	}
	return sh
}

// zoneNames are the five steps of the colour scale, easiest first.
var zoneNames = []string{"Easy, under 60%", "Endurance, 60-75%", "Tempo, 76-90%", "Threshold, 91-102%", "VO2max, over 102%"}

// zone returns 1 to 5 for a percentage of FTP.
func zone(percent int) int {
	switch {
	case percent < 60:
		return 1
	case percent <= 75:
		return 2
	case percent <= 90:
		return 3
	case percent <= 102:
		return 4
	default:
		return 5
	}
}

// target writes a power target, with watts when the FTP is known.
func target(s workout.Step, ftp int) string {
	a, b, sep := s.Target.Low, s.Target.High, "–"
	if s.Ramp {
		sep = " to "
	}
	if a == b {
		if ftp > 0 {
			return fmt.Sprintf("%d%% (%d W)", a, watts(ftp, a))
		}
		return fmt.Sprintf("%d%%", a)
	}
	if ftp > 0 {
		return fmt.Sprintf("%d%s%d%% (%d%s%d W)", a, sep, b, watts(ftp, a), sep, watts(ftp, b))
	}
	return fmt.Sprintf("%d%s%d%% of FTP", a, sep, b)
}

func watts(ftp, percent int) int { return (ftp*percent + 50) / 100 }

// clock writes a moment in the ride the way a bike computer does.
func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func length(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02d", int(d.Hours()), int(d.Minutes())%60)
	case d%time.Minute == 0:
		return fmt.Sprintf("%d min", d/time.Minute)
	default:
		return fmt.Sprintf("%d s", d/time.Second)
	}
}

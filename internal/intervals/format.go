package intervals

import (
	"fmt"
	"strings"
	"time"

	"rovets-trainer/internal/workout"
)

// WorkoutText writes a workout in the plain-text format that intervals.icu
// turns into structured steps for Garmin.
func WorkoutText(w workout.Workout) string {
	var sb strings.Builder
	for i, b := range w.Blocks {
		if i > 0 {
			sb.WriteString("\n")
		}
		title := b.Name
		if b.Repeat > 1 {
			title = strings.TrimSpace(fmt.Sprintf("%s %dx", title, b.Repeat))
		}
		if title != "" {
			sb.WriteString(title + "\n")
		}
		for _, s := range b.Steps {
			fmt.Fprintf(&sb, "- %s %s\n", length(s.Duration), target(s))
		}
	}
	return sb.String()
}

func length(d time.Duration) string {
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

func target(s workout.Step) string {
	switch {
	case s.Ramp:
		return fmt.Sprintf("ramp %d-%d%%", s.Target.Low, s.Target.High)
	case s.Target.Low == s.Target.High:
		return fmt.Sprintf("%d%%", s.Target.Low)
	default:
		return fmt.Sprintf("%d-%d%%", s.Target.Low, s.Target.High)
	}
}

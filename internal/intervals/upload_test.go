package intervals

import (
	"testing"
	"time"
)

func TestUploadOf(t *testing.T) {
	const early, late = "2026-01-15T15:22:02.642+00:00", "2026-01-15T16:07:41.000+00:00"
	now := time.Date(2026, 1, 15, 18, 30, 0, 0, time.FixedZone("EET", 2*60*60))
	for name, tt := range map[string]struct {
		e        Event
		uploaded string
		want     UploadState
	}{
		"uploaded":       {Event{Start: "2026-01-16T00:00:00", Updated: early}, late, Uploaded},
		"changed since":  {Event{Start: "2026-01-16T00:00:00", Updated: late}, early, UploadWaiting},
		"never uploaded": {Event{Start: "2026-01-16T00:00:00", Updated: late}, "", UploadWaiting},
		"no change time": {Event{Start: "2026-01-16T00:00:00"}, late, UploadUnknown},
		"a week ahead":   {Event{Start: "2026-01-22T00:00:00", Updated: early}, late, UploadLater},
		"failed":         {Event{Start: "2026-01-16T00:00:00", Updated: early, PushErrors: []PushError{{"GARMIN", "internal"}}}, late, UploadFailed},
	} {
		got := UploadOf(tt.e, tt.uploaded, now)
		if got.State != tt.want {
			t.Errorf("%s: got %v, want %v", name, got.State, tt.want)
		}
		if tt.want == Uploaded && got.At.Format("15:04") != "18:07" {
			t.Errorf("times must be local, got %v", got.At)
		}
	}
}

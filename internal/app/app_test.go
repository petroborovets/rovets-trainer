package app

import (
	"testing"
	"time"
)

func TestNextMonday(t *testing.T) {
	for day, want := range map[int]int{25: 28, 27: 28, 28: 28, 29: 35} {
		now := time.Date(2026, 12, day, 18, 0, 0, 0, time.UTC)
		if got := nextMonday(now); !got.Equal(time.Date(2026, 12, want, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%d December: got %v", day, got)
		}
	}
}

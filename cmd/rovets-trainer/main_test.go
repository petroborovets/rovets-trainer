package main

import (
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	now := time.Date(2026, 1, 28, 22, 30, 0, 0, time.Local)
	for s, valid := range map[string]bool{
		"2026-01-27": false, "2026-01-28": true, "2026-02-03": true, "2026-02-04": false, "tomorrow": false,
	} {
		if _, err := parseDate(s, now); (err == nil) != valid {
			t.Errorf("%s: valid=%v, got %v", s, valid, err)
		}
	}
}

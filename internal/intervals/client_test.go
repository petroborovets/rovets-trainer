package intervals

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rovets-trainer/internal/workout"
)

func TestWorkoutText(t *testing.T) {
	want := `Warmup
- 5m ramp 45-65%

Main set 3x
- 90s 80-85%
- 90s 55%

Cooldown
- 3m 50%
`
	if got := WorkoutText(workout.RoundTripTest()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRequestsAreAuthenticatedAndDecoded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if user != "API_KEY" || pass != "secret" {
			t.Errorf("wrong credentials: %q %q", user, pass)
		}
		if got, want := r.URL.String(), "/api/v1/athlete/0/wellness?newest=2026-01-07&oldest=2026-01-01"; got != want {
			t.Errorf("got URL %s, want %s", got, want)
		}
		w.Write([]byte(`[{"id":"2026-01-01","hrv":61.5,"restingHR":null}]`))
	}))
	defer srv.Close()

	c := New("secret")
	c.BaseURL = srv.URL
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	days, err := c.Wellness(context.Background(), from, from.AddDate(0, 0, 6))
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 || days[0].HRV == nil || *days[0].HRV != 61.5 || days[0].RestingHR != nil {
		t.Fatalf("unexpected result: %+v", days)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		status int
		body   string
		want   string
	}{
		{401, "", ErrBadKey.Error()},
		{403, "blocked", "blocked"},
		{429, "", "in 30 seconds"},
		{500, "boom", "boom"},
		{200, "<html>", "unexpected reply"},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(tt.status)
			w.Write([]byte(tt.body))
		}))
		c := New("secret")
		c.BaseURL = srv.URL
		_, err := c.Athlete(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("status %d: got %v, want it to contain %q", tt.status, err, tt.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("status %d: the error leaks the API key", tt.status)
		}
		if tt.status == 401 && !errors.Is(err, ErrBadKey) {
			t.Error("401 should be ErrBadKey")
		}
	}
}

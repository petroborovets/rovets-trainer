// Package intervals talks to the intervals.icu API, which syncs with Garmin
// Connect in both directions.
//
// API reference: https://intervals.icu/api/v1/docs
package intervals

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://intervals.icu"

// ErrBadKey means intervals.icu rejected the API key.
var ErrBadKey = errors.New("intervals.icu rejected the API key: check it under Settings > Developer Settings")

// Client calls the API as the owner of one personal API key.
type Client struct {
	BaseURL string
	key     string
	http    *http.Client
}

// New returns a client for the given personal API key.
func New(key string) *Client {
	return &Client{BaseURL: defaultBaseURL, key: key, http: &http.Client{Timeout: 30 * time.Second}}
}

// Athlete holds the account settings that decide whether Garmin sync works.
type Athlete struct {
	SyncsActivities bool            `json:"icu_garmin_sync_activities"`
	SyncsWellness   bool            `json:"icu_garmin_download_wellness"`
	UploadsWorkouts bool            `json:"icu_garmin_upload_workouts"`
	LastUpload      string          `json:"icu_garmin_last_upload"`
	SportSettings   []SportSettings `json:"sportSettings"`
}

// SportSettings holds thresholds for a group of activity types.
type SportSettings struct {
	Types []string `json:"types"`
	FTP   int      `json:"ftp"`
}

// CyclingFTP returns the FTP in watts, or 0 when none is set.
func (a Athlete) CyclingFTP() int {
	for _, s := range a.SportSettings {
		for _, t := range s.Types {
			if t == "Ride" {
				return s.FTP
			}
		}
	}
	return 0
}

// Wellness is one day of health data. Nil means the device sent nothing.
type Wellness struct {
	Date       string   `json:"id"`
	HRV        *float64 `json:"hrv"`
	RestingHR  *int     `json:"restingHR"`
	SleepSecs  *int     `json:"sleepSecs"`
	SleepScore *float64 `json:"sleepScore"`
	// Load is the training load of all sessions that day, from every source.
	Load *float64 `json:"ctlLoad"`
}

// Activity is a completed session.
type Activity struct {
	ID            string `json:"id"`
	Start         string `json:"start_date_local"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Source        string `json:"source"`
	Device        string `json:"device_name"`
	MovingSecs    int    `json:"moving_time"`
	AvgWatts      *int   `json:"icu_weighted_avg_watts"`
	RPE           *int   `json:"icu_rpe"`
	Feel          *int   `json:"feel"`
	PairedEventID *int   `json:"paired_event_id"`
}

// Event is a calendar entry, such as a planned workout.
type Event struct {
	ID int `json:"id,omitempty"`
	// ExternalID is our own mark. intervals.icu keeps it, but replaces any "uid"
	// we send with its own, so saving twice always makes two entries.
	ExternalID  string      `json:"external_id,omitempty"`
	Category    string      `json:"category"`
	Type        string      `json:"type"`
	Start       string      `json:"start_date_local"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Indoor      bool        `json:"indoor"`
	MovingSecs  int         `json:"moving_time,omitempty"`
	Load        int         `json:"icu_training_load,omitempty"`
	Updated     string      `json:"updated,omitempty"`
	PushErrors  []PushError `json:"push_errors,omitempty"`
}

// PushError explains why a workout did not reach a service such as Garmin.
type PushError struct {
	Service string `json:"service"`
	Message string `json:"message"`
}

// Athlete returns the key owner's settings.
func (c *Client) Athlete(ctx context.Context) (Athlete, error) {
	var a Athlete
	err := c.do(ctx, http.MethodGet, "", nil, nil, &a)
	return a, err
}

// Wellness returns health data between two dates, inclusive.
func (c *Client) Wellness(ctx context.Context, from, to time.Time) ([]Wellness, error) {
	var w []Wellness
	err := c.do(ctx, http.MethodGet, "/wellness", between(from, to), nil, &w)
	return w, err
}

// Activities returns completed sessions between two dates, newest first.
func (c *Client) Activities(ctx context.Context, from, to time.Time) ([]Activity, error) {
	q := between(from, to)
	q.Set("newest", day(to)+"T23:59:59")
	var a []Activity
	err := c.do(ctx, http.MethodGet, "/activities", q, nil, &a)
	return a, err
}

// PlannedWorkouts returns planned workouts between two dates, inclusive.
func (c *Client) PlannedWorkouts(ctx context.Context, from, to time.Time) ([]Event, error) {
	q := between(from, to)
	q.Set("category", "WORKOUT")
	var e []Event
	err := c.do(ctx, http.MethodGet, "/events", q, nil, &e)
	return e, err
}

// CreateEvents adds events in one request, so that a single Garmin upload
// covers all of them.
func (c *Client) CreateEvents(ctx context.Context, e []Event) ([]Event, error) {
	var saved []Event
	q := url.Values{"upsert": {"false"}, "upsertOnUid": {"false"}, "updatePlanApplied": {"false"}}
	err := c.do(ctx, http.MethodPost, "/events/bulk", q, e, &saved)
	return saved, err
}

// UpdateEvent changes the entry with the event's ID and returns it as saved.
func (c *Client) UpdateEvent(ctx context.Context, e Event) (Event, error) {
	// intervals.icu works these out from the steps, or sets them itself.
	e.MovingSecs, e.Load, e.Updated, e.PushErrors = 0, 0, "", nil
	var saved Event
	err := c.do(ctx, http.MethodPut, "/events/"+strconv.Itoa(e.ID), nil, e, &saved)
	return saved, err
}

// DeleteEvent removes one calendar entry.
func (c *Client) DeleteEvent(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodDelete, "/events/"+strconv.Itoa(id), nil, nil, nil)
}

// do sends one request. Athlete "0" means the owner of the key.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	u := c.BaseURL + "/api/v1/athlete/0" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth("API_KEY", c.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "training-planner/0.1")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach intervals.icu: %w", err)
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return ErrBadKey
	case res.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("intervals.icu asked us to slow down: try again in %s seconds", res.Header.Get("Retry-After"))
	case res.StatusCode < 200 || res.StatusCode > 299:
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return fmt.Errorf("intervals.icu returned %s: %s", res.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("unexpected reply from intervals.icu: %w", err)
	}
	return nil
}

func day(t time.Time) string { return t.Format(time.DateOnly) }

func between(from, to time.Time) url.Values {
	return url.Values{"oldest": {day(from)}, "newest": {day(to)}}
}

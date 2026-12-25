// Package fakeintervals is a small stand-in for intervals.icu, for tests.
package fakeintervals

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rovets-trainer/internal/intervals"
)

// Key is the only API key it accepts.
const Key = "good-key"

// Server keeps a calendar in memory. Like the real service, it always creates
// a new entry for every event it is sent.
type Server struct {
	Now time.Time

	mu   sync.Mutex
	Down bool
	// FailUpdates makes the nth next update fail.
	FailUpdates int
	Events      []intervals.Event
	Activities  []intervals.Activity
	LastUpload  string
	Wellness    func(daysAgo int) string // extra JSON fields for a day
	nextID      int
}

// Update changes the server's state safely while it runs.
func (s *Server) Update(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, key, _ := r.BasicAuth(); key != Key {
		http.Error(w, "{}", http.StatusUnauthorized)
		return
	}
	if s.Down {
		http.Error(w, "{}", http.StatusBadGateway)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/athlete/0")
	switch {
	case r.Method == "GET" && path == "":
		fmt.Fprintf(w, `{"icu_garmin_sync_activities":true,"icu_garmin_download_wellness":true,"icu_garmin_upload_workouts":true,
			"icu_garmin_last_upload":%q,"sportSettings":[{"types":["Ride"],"ftp":285}]}`, s.LastUpload)
	case r.Method == "GET" && path == "/wellness":
		var days []string
		for i := range 100 {
			extra := ""
			if s.Wellness != nil {
				extra = s.Wellness(i)
			}
			d := s.Now.AddDate(0, 0, -i).Format(time.DateOnly)
			if d >= r.FormValue("oldest") && d <= r.FormValue("newest") {
				days = append(days, fmt.Sprintf(`{"id":%q,"ctlLoad":42%s}`, d, extra))
			}
		}
		fmt.Fprintf(w, "[%s]", strings.Join(days, ","))
	case r.Method == "GET" && path == "/activities":
		json.NewEncoder(w).Encode(append([]intervals.Activity{}, s.Activities...))
	case r.Method == "GET" && path == "/events":
		out := []intervals.Event{}
		for _, e := range s.Events {
			if d := e.Start[:len(time.DateOnly)]; d >= r.FormValue("oldest") && d <= r.FormValue("newest") {
				out = append(out, e)
			}
		}
		json.NewEncoder(w).Encode(out)
	case r.Method == "POST" && path == "/events/bulk":
		var in []intervals.Event
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for i := range in {
			s.nextID++
			in[i].ID, in[i].MovingSecs, in[i].Updated = 1000+s.nextID, seconds(in[i].Description), s.Now.UTC().Format(time.RFC3339)
		}
		s.Events = append(s.Events, in...)
		s.LastUpload = s.Now.UTC().Add(time.Second).Format(time.RFC3339)
		json.NewEncoder(w).Encode(in)
	case r.Method == "PUT" && strings.HasPrefix(path, "/events/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "/events/"))
		for i := range s.Events {
			if s.Events[i].ID != id {
				continue
			}
			if s.FailUpdates > 0 {
				if s.FailUpdates--; s.FailUpdates == 0 {
					http.Error(w, "{}", http.StatusBadGateway)
					return
				}
			}
			e := s.Events[i]
			json.NewDecoder(r.Body).Decode(&e)
			e.MovingSecs = seconds(e.Description)
			s.Events[i] = e
			json.NewEncoder(w).Encode(e)
			return
		}
		http.Error(w, "{}", http.StatusNotFound)
	case r.Method == "DELETE" && strings.HasPrefix(path, "/events/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "/events/"))
		var keep []intervals.Event
		for _, e := range s.Events {
			if e.ID != id {
				keep = append(keep, e)
			}
		}
		s.Events = keep
		fmt.Fprint(w, "{}")
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, http.StatusInternalServerError)
	}
}

// seconds adds up the steps of a workout text, such as "4x" and "- 4m 110%".
func seconds(text string) int {
	total, repeat := 0, 1
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			repeat = 1
			continue
		}
		if step, ok := strings.CutPrefix(line, "- "); ok {
			for _, f := range strings.Fields(step) {
				if d, err := time.ParseDuration(f); err == nil {
					total += repeat * int(d.Seconds())
					break
				}
			}
			continue
		}
		f := strings.Fields(line)
		if n, err := strconv.Atoi(strings.TrimSuffix(f[len(f)-1], "x")); err == nil && strings.HasSuffix(f[len(f)-1], "x") {
			repeat = n
		}
	}
	return total
}

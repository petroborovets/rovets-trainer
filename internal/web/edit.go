package web

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rovets-trainer/internal/store"
	"rovets-trainer/internal/workout"
)

type editView struct {
	ID     int64
	Name   string
	When   string
	Total  string
	Sent   bool
	Easy   bool // already an easy ride of at most an hour
	Shape  shape
	Days   []dayOption
	Blocks []editBlock
}

type dayOption struct {
	Value, Label string
	Selected     bool
}

type editBlock struct {
	Name, Field, Repeat string
	Repeats             bool
	Steps               []editStep
}

type editStep struct {
	Field, Minutes, Low, High string
	Ramp                      bool
}

func (s *Server) editing(h func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return s.locked(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h(w, r, id)
	})
}

func (s *Server) showEdit(w http.ResponseWriter, r *http.Request, id int64) {
	x, week, err := s.app.Session(id)
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	s.renderEdit(w, x, week, r, nil)
}

// renderEdit shows the stored session, or what the rider typed when r has it.
func (s *Server) renderEdit(w http.ResponseWriter, x store.Session, week []store.Session, r *http.Request, f *flash) {
	v := editView{
		ID: x.ID, Name: x.Workout.Name, When: x.Date.Format("Monday 2 January"), Total: length(x.Workout.Duration()),
		Sent: x.State == store.Sent, Easy: x.Kind == "Endurance" && x.Workout.Duration() <= time.Hour,
		Shape: drawShape(x.Workout, 640, 160, 0),
	}
	taken := map[string]store.Session{}
	for _, o := range week {
		taken[o.Date.Format(time.DateOnly)] = o
	}
	for i := range 7 {
		d := x.WeekStart.AddDate(0, 0, i)
		if d.Before(startOfDay(s.app.Now())) {
			continue
		}
		o := dayOption{Value: d.Format(time.DateOnly), Label: d.Format("Monday 2 January"), Selected: d.Equal(x.Date)}
		if t, ok := taken[o.Value]; ok && !o.Selected {
			if t.State == store.Skipped {
				continue
			}
			o.Label += ", swap with " + t.Workout.Name
		}
		v.Days = append(v.Days, o)
	}
	value := func(field, stored string) string {
		if r != nil && r.Form.Has(field) {
			return r.Form.Get(field)
		}
		return stored
	}
	for i, b := range x.Workout.Blocks {
		e := editBlock{Name: b.Name, Field: fmt.Sprintf("repeat%d", i), Repeats: b.Repeat > 1 || len(b.Steps) > 1}
		e.Repeat = value(e.Field, strconv.Itoa(b.Repeat))
		for j, st := range b.Steps {
			f := fmt.Sprintf("%d-%d", i, j)
			e.Steps = append(e.Steps, editStep{
				Field: f, Ramp: st.Ramp,
				Minutes: value("min"+f, number(math.Round(st.Duration.Minutes()*100)/100)),
				Low:     value("low"+f, strconv.Itoa(st.Target.Low)),
				High:    value("high"+f, strconv.Itoa(st.Target.High)),
			})
		}
		v.Blocks = append(v.Blocks, e)
	}
	s.render(w, http.StatusOK, "edit", page{Title: "Change workout", Active: "plan", Flash: f, Data: v})
}

func (s *Server) saveSteps(w http.ResponseWriter, r *http.Request, id int64) {
	x, week, err := s.app.Session(id)
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	if err = r.ParseForm(); err == nil {
		var blocks []workout.Block
		if blocks, err = readBlocks(r, x.Workout.Blocks); err == nil {
			err = s.app.Edit(r.Context(), id, blocks)
		}
	}
	if err != nil {
		s.renderEdit(w, x, week, r, bad(err))
		return
	}
	s.changed(w, r, x, x.Date, "Workout saved")
}

func (s *Server) moveSession(w http.ResponseWriter, r *http.Request, id int64) {
	x, _, err := s.app.Session(id)
	var to time.Time
	if err == nil {
		to, err = time.ParseInLocation(time.DateOnly, r.FormValue("day"), s.app.Now().Location())
	}
	if err == nil {
		err = s.app.Move(r.Context(), id, to)
	}
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	s.changed(w, r, x, to, "Moved to "+to.Format("Monday 2 January"))
}

func (s *Server) makeEasy(w http.ResponseWriter, r *http.Request, id int64) {
	x, _, err := s.app.Session(id)
	if err == nil {
		err = s.app.MakeEasy(r.Context(), id)
	}
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	s.changed(w, r, x, x.Date, x.Date.Format("Monday")+" is now an easy ride")
}

func (s *Server) removeSession(w http.ResponseWriter, r *http.Request, id int64) {
	x, _, err := s.app.Session(id)
	if err == nil {
		err = s.app.Remove(r.Context(), id)
	}
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	text := x.Workout.Name + " was removed from your plan"
	if x.State == store.Sent {
		text += " and your intervals.icu calendar"
	}
	s.done(w, r, "/", &flash{Text: text + "."})
}

// changed reports a change, and warns about hard days in a row.
func (s *Server) changed(w http.ResponseWriter, r *http.Request, x store.Session, day time.Time, text string) {
	f := &flash{Text: text + "."}
	if x.State == store.Sent {
		f.Text = text + ", on your intervals.icu calendar too."
	}
	if s.app.HardInARow(day) || s.app.HardInARow(x.Date) {
		f.Lines = []string{"You now have two hard days in a row. An easy day between them usually works better."}
	}
	s.done(w, r, "/", f)
}

// readBlocks applies the form to the stored steps. A time of 0 removes a step.
func readBlocks(r *http.Request, stored []workout.Block) ([]workout.Block, error) {
	var out []workout.Block
	total := 0.0
	for i, b := range stored {
		nb := workout.Block{Name: b.Name, Repeat: b.Repeat}
		if f := fmt.Sprintf("repeat%d", i); r.Form.Has(f) {
			n, err := strconv.Atoi(strings.TrimSpace(r.Form.Get(f)))
			if err != nil || n < 1 || n > 50 {
				return nil, errors.New("times must be a whole number from 1 to 50")
			}
			nb.Repeat = n
		}
		for j, old := range b.Steps {
			f := fmt.Sprintf("%d-%d", i, j)
			minutes, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(r.Form.Get("min"+f)), ",", ".", 1), 64)
			if err != nil || !(minutes >= 0 && minutes <= 600) {
				return nil, errors.New("minutes must be a number from 0 to 600")
			}
			low, err1 := strconv.Atoi(strings.TrimSpace(r.Form.Get("low" + f)))
			high, err2 := strconv.Atoi(strings.TrimSpace(r.Form.Get("high" + f)))
			if err1 != nil || err2 != nil {
				return nil, errors.New("power must be a whole percentage of FTP")
			}
			d := time.Duration(math.Round(minutes*60)) * time.Second
			if d == 0 {
				continue
			}
			if low < 20 || low > 200 || high < 20 || high > 200 {
				return nil, errors.New("power must be from 20 to 200% of FTP")
			}
			if low > high && !old.Ramp {
				low, high = high, low
			}
			total += minutes * float64(nb.Repeat)
			nb.Steps = append(nb.Steps, workout.Step{Duration: d, Target: workout.Target{Low: low, High: high}, Ramp: old.Ramp})
		}
		if len(nb.Steps) > 0 {
			out = append(out, nb)
		}
	}
	switch {
	case len(out) == 0:
		return nil, errors.New("this would leave no steps, remove the workout instead")
	case total > 720:
		return nil, errors.New("a workout can be at most 12 hours long")
	}
	return out, nil
}

// Package web is the app's interface: a few pages served only to this computer.
package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"reflect"
	"rovets-trainer/internal/store"
	"strconv"
	"strings"
	"sync"
	"time"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/config"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/publish"
	"rovets-trainer/internal/roundtrip"
	"rovets-trainer/internal/secrets"
)

//go:embed templates static
var files embed.FS

const weeksToPlan = 4

// PingPrefix starts the answer to /ping, so that another program on the same
// port is not mistaken for this app.
const PingPrefix = "rovets-trainer "

// Server is the web interface.
type Server struct {
	app     *app.App
	version string
	quit    func()
	pages   map[string]*template.Template

	mu     sync.Mutex // one change at a time
	flash  *flash
	flashM sync.Mutex
}

// flash is a message shown once, on the next page.
type flash struct {
	Bad   bool
	Text  string
	Lines []string
}

type page struct {
	Title  string
	Active string // empty hides the menu
	Flash  *flash
	Data   any
	Theme  config.Theme // set by render
}

// New builds the server. quit is called when the rider presses Quit.
func New(a *app.App, version string, quit func()) *Server {
	s := &Server{app: a, version: version, quit: quit, pages: map[string]*template.Template{}}
	for _, name := range []string{"plan", "edit", "setup", "profile", "connection", "rules", "stopped"} {
		s.pages[name] = template.Must(template.ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
	}
	return s
}

// Handler returns all pages, protected against other websites.
func (s *Server) Handler() http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, PingPrefix, s.version) })
	mux.HandleFunc("GET /{$}", s.showPlan)
	mux.HandleFunc("POST /create", s.locked(s.createPlan))
	mux.HandleFunc("POST /clear", s.locked(s.clearPlan))
	mux.HandleFunc("POST /send", s.locked(s.sendWeek))
	mux.HandleFunc("GET /session/{id}", s.editing(s.showEdit))
	mux.HandleFunc("POST /session/{id}/move", s.editing(s.moveSession))
	mux.HandleFunc("POST /session/{id}/steps", s.editing(s.saveSteps))
	mux.HandleFunc("POST /session/{id}/easy", s.editing(s.makeEasy))
	mux.HandleFunc("POST /session/{id}/remove", s.editing(s.removeSession))
	mux.HandleFunc("POST /ease-week", s.locked(s.easeWeek))
	mux.HandleFunc("POST /adjust-effort", s.locked(s.adjustEffort))
	mux.HandleFunc("GET /setup", func(w http.ResponseWriter, r *http.Request) { s.showSetup(w, "") })
	mux.HandleFunc("POST /setup", s.locked(s.saveKey))
	mux.HandleFunc("GET /profile", s.showProfile)
	mux.HandleFunc("POST /profile", s.locked(s.saveProfile))
	mux.HandleFunc("GET /connection", s.showConnection)
	mux.HandleFunc("POST /test", s.locked(s.sendTest))
	mux.HandleFunc("POST /test/remove", s.locked(s.removeTest))
	mux.HandleFunc("GET /rules", func(w http.ResponseWriter, r *http.Request) {
		s.render(w, http.StatusOK, "rules", page{Title: "Training rules", Active: "rules", Data: plan.Rules})
	})
	mux.HandleFunc("POST /theme", s.locked(s.saveTheme))
	mux.HandleFunc("POST /quit", func(w http.ResponseWriter, r *http.Request) {
		s.render(w, http.StatusOK, "stopped", page{Title: "Stopped"})
		time.AfterFunc(time.Second, s.quit) // the page still has to load its style
	})
	return protect(mux)
}

// protect keeps other websites open in the same browser away from the rider's
// data: they can neither read pages (by pointing their own name at this
// computer) nor press buttons.
func protect(next http.Handler) http.Handler {
	guarded := http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "This app only answers to this computer.", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		guarded.ServeHTTP(w, r)
	})
}

func (s *Server) locked(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		h(w, r)
	}
}

func (s *Server) render(w http.ResponseWriter, code int, name string, p page) {
	if p.Flash == nil {
		s.flashM.Lock()
		p.Flash, s.flash = s.flash, nil
		s.flashM.Unlock()
	}
	p.Theme = config.LoadTheme(s.themePath())
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "layout", p); err != nil {
		log.Printf("page %s: %v", name, err)
		http.Error(w, "This page could not be shown.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	buf.WriteTo(w)
}

// done goes back to a page and shows a message there.
func (s *Server) done(w http.ResponseWriter, r *http.Request, to string, f *flash) {
	s.flashM.Lock()
	s.flash = f
	s.flashM.Unlock()
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func bad(err error) *flash { return &flash{Bad: true, Text: sentence(err.Error())} }

// ready sends the rider to the first setup step that is still missing.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) (plan.Profile, bool) {
	if _, err := s.app.Key(); errors.Is(err, secrets.ErrNotSet) {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return plan.Profile{}, false
	} else if err != nil {
		s.showSetup(w, sentence(err.Error()))
		return plan.Profile{}, false
	}
	p, err := s.app.Profile()
	if err != nil {
		if !errors.Is(err, config.ErrNoProfile) {
			s.done(w, r, "/profile", bad(err))
		} else {
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
		}
		return p, false
	}
	return p, true
}

func (s *Server) showPlan(w http.ResponseWriter, r *http.Request) {
	profile, ok := s.ready(w, r)
	if !ok {
		return
	}
	saved, err := s.app.Saved()
	if err != nil {
		s.fail(w, err)
		return
	}
	now := s.app.Now()
	v := planView{Hours: hours(profile), Zones: zoneNames, OnlyHere: true}
	last := now
	if len(saved) > 0 {
		last = saved[len(saved)-1].WeekStart.AddDate(0, 0, 6)
	}
	for _, x := range saved {
		v.OnlyHere = v.OnlyHere && x.State == store.Planned
	}
	live, err := s.app.Live(r.Context(), last)
	if errors.Is(err, intervals.ErrBadKey) {
		s.showSetup(w, sentence(err.Error()))
		return
	}
	if err != nil {
		v.Offline = sentence(err.Error())
		if len(saved) > 0 {
			v.Weeks = savedView(saved, nil, now)
		}
	} else {
		v.FTP = live.Athlete.CyclingFTP()
		if len(saved) > 0 { // else the page says there is no plan
			v.Weeks = savedView(saved, &live, now)
		}
		v.Daily = daily(s.app, live)
	}
	v.showEvent(profile, now)
	if v.Next, err = nextWeek(s.app.Store, now); err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, http.StatusOK, "plan", page{Title: "Calendar", Active: "plan", Data: v})
}

// makePlan builds a plan and saves it in place of the weeks not sent yet.
func (s *Server) makePlan(ctx context.Context) error {
	weeks, err := s.app.NewPlan(ctx, weeksToPlan)
	if err != nil {
		return err
	}
	return s.app.Use(weeks)
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	saved, err := s.app.Saved()
	if err == nil && len(saved) == 0 { // else the button was pressed twice
		err = s.makePlan(r.Context())
	}
	if err != nil {
		s.done(w, r, "/", bad(err))
		return
	}
	s.done(w, r, "/", nil)
}

func (s *Server) clearPlan(w http.ResponseWriter, r *http.Request) {
	left, err := s.app.Clear(r.Context())
	f := &flash{Text: "Your plan is cleared."}
	if err != nil {
		f = bad(err)
		f.Lines = append(f.Lines, "The plan was not fully cleared. Please try again.")
	}
	for _, x := range left {
		f.Lines = append(f.Lines, fmt.Sprintf("%s, %s was left as it is on your intervals.icu calendar, because you rode or changed it.", x.Date.Format("Monday 2 January"), x.Workout.Name))
	}
	s.done(w, r, "/", f)
}

func (s *Server) sendWeek(w http.ResponseWriter, r *http.Request) {
	next, err := publish.Next(s.app.Store, s.app.Now())
	if err != nil || next.Start.Format(time.DateOnly) != r.FormValue("week") {
		s.done(w, r, "/", &flash{Text: "That week has already been sent."})
		return
	}
	results, err := s.app.SendNextWeek(r.Context())
	f := &flash{Text: "Week from " + next.Start.Format("2 January") + " is on your intervals.icu calendar. Each workout goes to Garmin about a week before its day."}
	for _, x := range results {
		if x.Outcome == publish.LeftOut {
			f.Lines = append(f.Lines, fmt.Sprintf("%s: %s was left out, because %s.", x.Date.Format("Monday"), x.Name, x.Reason))
		}
	}
	if err != nil {
		f.Bad, f.Text = true, sentence(err.Error())
	} else if err := s.app.Extend(r.Context(), weeksToPlan); err != nil {
		log.Printf("extend the plan: %v", err) // tried again with the next week
	}
	s.done(w, r, "/", f)
}

func (s *Server) easeWeek(w http.ResponseWriter, r *http.Request) {
	n, err := s.app.EaseWeek(r.Context())
	s.adjusted(w, r, n, "made easy", err)
}

func (s *Server) adjustEffort(w http.ResponseWriter, r *http.Request) {
	n, err := s.app.AdjustEffort(r.Context())
	s.adjusted(w, r, n, "adjusted", err)
}

func (s *Server) adjusted(w http.ResponseWriter, r *http.Request, n int, what string, err error) {
	f := &flash{Text: fmt.Sprintf("%d workouts %s. Your intervals.icu calendar matches if they were already sent.", n, what)}
	if n == 1 {
		f.Text = fmt.Sprintf("1 workout %s. Your intervals.icu calendar matches if it was already sent.", what)
	}
	if n == 0 {
		f.Text = "There was nothing left to change."
	}
	if err != nil {
		f.Bad = true
		f.Lines = strings.Split(sentence(err.Error()), "\n")
	}
	s.done(w, r, "/", f)
}

func (s *Server) showSetup(w http.ResponseWriter, problem string) {
	_, err := s.app.Key()
	p := page{Title: "Connect", Data: err == nil}
	if err == nil {
		p.Active = "connection"
	}
	if problem != "" {
		p.Flash = &flash{Bad: true, Text: problem}
	}
	s.render(w, http.StatusOK, "setup", p)
}

func (s *Server) saveKey(w http.ResponseWriter, r *http.Request) {
	if err := s.app.Connect(r.Context(), strings.TrimSpace(r.FormValue("key"))); err != nil {
		s.showSetup(w, sentence(err.Error()))
		return
	}
	s.done(w, r, "/", &flash{Text: "Connected. Your key is saved in the system keychain."})
}

type profileView struct {
	HasPlan  bool
	New      bool
	MinHours string
	MaxHours string
	Event    eventForm
	Days     []dayChoice
}

type eventForm struct{ Name, Date, Hours string }

type dayChoice struct {
	Value, Name string
	Ride, Long  bool
}

func (s *Server) showProfile(w http.ResponseWriter, r *http.Request) {
	p, err := s.app.Profile()
	isNew := err != nil
	if isNew {
		p = plan.Profile{MinHours: 5, MaxHours: 7, Days: []plan.Day{1, 3, 5, 6}, LongDay: 6}
	}
	s.renderProfile(w, p, isNew, nil)
}

func (s *Server) renderProfile(w http.ResponseWriter, p plan.Profile, isNew bool, f *flash) {
	saved, _ := s.app.Saved()
	v := profileView{New: isNew, HasPlan: len(saved) > 0, MinHours: number(p.MinHours), MaxHours: number(p.MaxHours)}
	if e := p.Event; e != nil {
		v.Event = eventForm{Name: e.Name, Date: e.Date}
		if e.Hours > 0 {
			v.Event.Hours = number(e.Hours)
		}
	}
	for d := range plan.Day(7) {
		c := dayChoice{Value: d.String(), Name: time.Weekday((int(d) + 1) % 7).String(), Long: p.LongDay == d}
		for _, x := range p.Days {
			c.Ride = c.Ride || x == d
		}
		v.Days = append(v.Days, c)
	}
	pg := page{Title: "Training Plan", Flash: f, Data: v}
	if !isNew {
		pg.Active = "profile"
	}
	s.render(w, http.StatusOK, "profile", pg)
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request) {
	old, err := s.app.Profile()
	isNew := err != nil
	p, err := readProfile(r)
	if err == nil && p.Event != nil {
		if day, e := p.Event.On(s.app.Now().Location()); e == nil && day.Before(startOfDay(s.app.Now())) {
			err = errors.New("your event is in the past, choose a later date or clear its name and date")
		}
	}
	if err == nil {
		err = s.app.SaveProfile(p)
	}
	if err != nil {
		s.renderProfile(w, p, isNew, bad(err))
		return
	}
	saved, err := s.app.Saved()
	switch {
	case err != nil:
	case isNew:
		if err = s.makePlan(r.Context()); err == nil {
			s.done(w, r, "/", nil)
			return
		}
		s.done(w, r, "/", bad(err)) // the page offers to create it again
		return
	case len(saved) == 0:
		s.done(w, r, "/", &flash{Text: "Saved."})
		return
	case reflect.DeepEqual(old, p):
		s.done(w, r, "/", &flash{Text: "Nothing changed."})
		return
	default:
		if err = s.makePlan(r.Context()); err == nil {
			s.done(w, r, "/", &flash{Text: "Saved. The weeks you haven't sent now match."})
			return
		}
	}
	// Without a new plan, the old answers still describe the one there is.
	if !isNew {
		err = errors.Join(err, s.app.SaveProfile(old))
	}
	s.renderProfile(w, p, isNew, &flash{Bad: true, Text: "Your changes were not saved. " + sentence(err.Error())})
}

func readProfile(r *http.Request) (plan.Profile, error) {
	p := plan.Profile{Goal: plan.GoalFTP}
	if err := r.ParseForm(); err != nil {
		return p, err
	}
	for _, v := range r.Form["day"] {
		d, err := plan.ParseDay(v)
		if err != nil {
			return p, err
		}
		p.Days = append(p.Days, d)
	}
	event := plan.Event{Name: strings.TrimSpace(r.FormValue("event")), Date: r.FormValue("event_date")}
	var badHours error
	if h := strings.TrimSpace(r.FormValue("event_hours")); h != "" {
		event.Hours, badHours = strconv.ParseFloat(strings.Replace(h, ",", ".", 1), 64)
	}
	if event.Name != "" || event.Date != "" {
		p.Event = &event
	}
	var err1, err2, err3 error
	p.LongDay, err3 = plan.ParseDay(r.FormValue("long"))
	p.MinHours, err1 = strconv.ParseFloat(strings.Replace(r.FormValue("min"), ",", ".", 1), 64)
	p.MaxHours, err2 = strconv.ParseFloat(strings.Replace(r.FormValue("max"), ",", ".", 1), 64)
	switch {
	case err1 != nil || err2 != nil:
		return p, errors.New("enter your weekly hours as numbers")
	case badHours != nil:
		return p, errors.New("enter the hours of your event as a number, or leave them empty")
	case err3 != nil:
		return p, errors.New("choose a day for the long ride")
	}
	return p, nil
}

type connectionView struct {
	Problem string
	Groups  []roundtrip.Group
}

func (s *Server) showConnection(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.ready(w, r); !ok {
		return
	}
	var v connectionView
	t, err := s.test()
	if err == nil {
		v.Groups, err = t.Report(r.Context())
	}
	if err != nil {
		v.Problem = sentence(err.Error())
	}
	for _, g := range v.Groups {
		for i := range g.Items {
			g.Items[i].Text = sentence(g.Items[i].Text)
		}
	}
	s.render(w, http.StatusOK, "connection", page{Title: "Connection", Active: "connection", Data: v})
}

func (s *Server) test() (roundtrip.Test, error) {
	api, err := s.app.API()
	return roundtrip.Test{API: api, Now: s.app.Now()}, err
}

func (s *Server) sendTest(w http.ResponseWriter, r *http.Request) {
	t, err := s.test()
	var msg string
	if err == nil {
		msg, err = t.Send(r.Context(), t.Now.AddDate(0, 0, 1), false)
	}
	if err != nil {
		s.done(w, r, "/connection", bad(err))
		return
	}
	s.done(w, r, "/connection", &flash{Text: msg})
}

func (s *Server) removeTest(w http.ResponseWriter, r *http.Request) {
	t, err := s.test()
	var n int
	if err == nil {
		n, err = t.Remove(r.Context())
	}
	switch {
	case err != nil:
		s.done(w, r, "/connection", bad(err))
	case n == 0:
		s.done(w, r, "/connection", &flash{Text: "There was no test workout to remove."})
	default:
		s.done(w, r, "/connection", &flash{Text: "Test workout removed."})
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.render(w, http.StatusOK, "plan", page{Title: "Calendar", Active: "plan", Flash: bad(err), Data: planView{}})
}

// Serve runs until the context ends.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(wait)
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

func hours(p plan.Profile) string { return number(p.MinHours) + "–" + number(p.MaxHours) }

func number(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// sentence makes an error message readable on a page.
func sentence(s string) string {
	if s == "" || strings.HasPrefix(s, "intervals.icu") {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

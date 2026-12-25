package web

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"rovets-trainer/internal/config"
)

// themePath keeps the theme next to the profile, so that it stays the same in
// every browser.
func (s *Server) themePath() string {
	return filepath.Join(filepath.Dir(s.app.ProfilePath), "theme")
}

// themeSwitch is the light and dark switch for one setting of the computer.
type themeSwitch struct {
	Class string // shows it only with that setting, see style.css
	Dark  bool   // how the page looks now
	Next  config.Theme
}

// Switches returns the switch for a light and for a dark computer, because only
// the browser knows which one it is. Switching back to the look of the computer
// makes the pages follow it again.
func (p page) Switches() []themeSwitch {
	light := themeSwitch{Class: "on-light", Next: config.ThemeDark}
	if p.Theme == config.ThemeDark {
		light.Dark, light.Next = true, config.ThemeSystem
	}
	dark := themeSwitch{Class: "on-dark", Dark: true, Next: config.ThemeLight}
	if p.Theme == config.ThemeLight {
		dark.Dark, dark.Next = false, config.ThemeSystem
	}
	return []themeSwitch{light, dark}
}

func (s *Server) saveTheme(w http.ResponseWriter, r *http.Request) {
	to := previousPage(r)
	if err := config.SaveTheme(s.themePath(), config.Theme(r.FormValue("theme"))); err != nil {
		s.done(w, r, to, bad(err))
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// previousPage is the page a button was pressed on. A page shown as the answer
// to another button can't be opened by its address, so that leads to the
// workout it was about, or to the calendar.
func previousPage(r *http.Request) string {
	u, err := url.Parse(r.Referer())
	if err != nil {
		return "/"
	}
	switch u.Path {
	case "/setup", "/profile", "/connection", "/rules":
		return u.Path
	}
	if rest, ok := strings.CutPrefix(u.Path, "/session/"); ok {
		id, _, _ := strings.Cut(rest, "/")
		return "/session/" + url.PathEscape(id)
	}
	return "/"
}

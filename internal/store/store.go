// Package store keeps the training plan in a SQLite file on this computer.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database driver, no C compiler needed

	"rovets-trainer/internal/plan"
)

// migrations upgrade the database one version at a time. Never change an entry
// that has been released: add a new one.
var migrations = []string{
	`CREATE TABLE sessions (
		id          INTEGER PRIMARY KEY,
		date        TEXT NOT NULL UNIQUE,
		week_start  TEXT NOT NULL,
		recovery    INTEGER NOT NULL,
		kind        TEXT NOT NULL,
		workout     TEXT NOT NULL,
		why         TEXT NOT NULL,
		state       TEXT NOT NULL DEFAULT 'planned',
		event_id    INTEGER,
		fingerprint TEXT,
		changed_at  TEXT NOT NULL
	)`,
	`CREATE TABLE settings (name TEXT PRIMARY KEY, value TEXT NOT NULL)`,
}

// State says what happened to a session.
type State string

const (
	Planned State = "planned"
	Sent    State = "sent"
	// Skipped sessions were left out because the rider had their own workout.
	Skipped State = "skipped"
)

// Session is a stored plan session.
type Session struct {
	plan.Session
	ID        int64
	WeekStart time.Time
	Recovery  bool
	State     State
	// EventID and Fingerprint describe the calendar entry of a sent session.
	EventID     int
	Fingerprint string
}

// Store is an open database.
type Store struct{ db *sql.DB }

// Open opens the database, creating or upgrading it when needed.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dataSource(filepath.ToSlash(abs)))
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(path); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return s, nil
}

// dataSource turns an absolute path into the address SQLite expects. Windows
// paths need an extra slash: file:///C:/Users/...
func dataSource(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "file://" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=busy_timeout(5000)"
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(path string) error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("it was made by a newer version of this program, please update")
	}
	if version > 0 && version < len(migrations) {
		backup := fmt.Sprintf("%s.v%d.%s.bak", path, version, time.Now().Format("20060102-150405"))
		if _, err := s.db.Exec("VACUUM INTO ?", backup); err != nil {
			return fmt.Errorf("backing up before the upgrade: %w", err)
		}
	}
	for ; version < len(migrations); version++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(migrations[version]); err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+1))
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ReplacePlanned saves weeks in place of every session that is still only
// planned from the first week on. Sent and skipped sessions are kept.
func (s *Store) ReplacePlanned(weeks []plan.Week, now time.Time) error {
	return s.add(weeks, now, true)
}

// Add saves more weeks and leaves everything that is already there alone.
func (s *Store) Add(weeks []plan.Week, now time.Time) error { return s.add(weeks, now, false) }

func (s *Store) add(weeks []plan.Week, now time.Time, replace bool) error {
	if len(weeks) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if replace {
		if _, err := tx.Exec("DELETE FROM sessions WHERE state = ? AND date >= ?", Planned, day(weeks[0].Start)); err != nil {
			return err
		}
	}
	for _, w := range weeks {
		for _, x := range w.Sessions {
			b, err := json.Marshal(x.Workout)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO sessions (date, week_start, recovery, kind, workout, why, changed_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (date) DO NOTHING`,
				day(x.Date), day(w.Start), w.Recovery, x.Kind, string(b), x.Why, now.UTC().Format(time.RFC3339)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// From returns the sessions on or after a day, in date order.
func (s *Store) From(t time.Time) ([]Session, error) {
	rows, err := s.db.Query(`SELECT id, date, week_start, recovery, kind, workout, why, state, COALESCE(event_id, 0), COALESCE(fingerprint, '') FROM sessions WHERE date >= ? ORDER BY date`, day(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		var date, week, wk string
		if err := rows.Scan(&x.ID, &date, &week, &x.Recovery, &x.Kind, &wk, &x.Why, &x.State, &x.EventID, &x.Fingerprint); err != nil {
			return nil, err
		}
		if x.Date, err = time.ParseInLocation(time.DateOnly, date, t.Location()); err != nil {
			return nil, err
		}
		if x.WeekStart, err = time.ParseInLocation(time.DateOnly, week, t.Location()); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(wk), &x.Workout); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// MarkSent records the calendar entry made for a session. The fingerprint
// describes it as sent, so that later edits by the rider can be recognised.
func (s *Store) MarkSent(id int64, eventID int, fingerprint string, now time.Time) error {
	return s.update(`UPDATE sessions SET state = ?, event_id = ?, fingerprint = ?, changed_at = ? WHERE id = ?`,
		Sent, eventID, fingerprint, now.UTC().Format(time.RFC3339), id)
}

// MarkSkipped records that a session was left out.
func (s *Store) MarkSkipped(id int64, now time.Time) error {
	return s.update(`UPDATE sessions SET state = ?, changed_at = ? WHERE id = ?`, Skipped, now.UTC().Format(time.RFC3339), id)
}

// Save stores the day, contents and calendar state of existing sessions. All
// of them change, or none.
func (s *Store) Save(now time.Time, sessions ...Session) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only one session fits on a day, so clear the days first to allow swaps.
	for _, x := range sessions {
		if _, err := tx.Exec("UPDATE sessions SET date = 'moving-' || id WHERE id = ?", x.ID); err != nil {
			return err
		}
	}
	for _, x := range sessions {
		b, err := json.Marshal(x.Workout)
		if err != nil {
			return err
		}
		res, err := tx.Exec("UPDATE sessions SET date = ?, kind = ?, workout = ?, why = ?, fingerprint = ?, changed_at = ? WHERE id = ?",
			day(x.Date), x.Kind, string(b), x.Why, x.Fingerprint, now.UTC().Format(time.RFC3339), x.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("session %d no longer exists (%v)", x.ID, err)
		}
	}
	return tx.Commit()
}

// Setting returns a saved value, or "" if there is none.
func (s *Store) Setting(name string) (string, error) {
	var v string
	err := s.db.QueryRow("SELECT value FROM settings WHERE name = ?", name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting saves a value.
func (s *Store) SetSetting(name, value string) error {
	_, err := s.db.Exec("INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", name, value)
	return err
}

// Delete removes a session.
func (s *Store) Delete(id int64) error { return s.update("DELETE FROM sessions WHERE id = ?", id) }

// Clear removes every session.
func (s *Store) Clear() error {
	_, err := s.db.Exec("DELETE FROM sessions")
	return err
}

func (s *Store) update(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("expected to change 1 session, changed %d (%v)", n, err)
	}
	return nil
}

func day(t time.Time) string { return t.Format(time.DateOnly) }

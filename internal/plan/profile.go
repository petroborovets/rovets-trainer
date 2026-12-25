package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Profile is what the rider tells us about themselves.
type Profile struct {
	Goal     string  `json:"goal"`
	MinHours float64 `json:"min_hours"`
	MaxHours float64 `json:"max_hours"`
	Days     []Day   `json:"days"`
	LongDay  Day     `json:"long_ride_day"`
	Event    *Event  `json:"event,omitempty"`
}

// GoalFTP is the only goal supported so far.
const GoalFTP = "ftp"

// Validate explains what is wrong with a profile in words the rider can act on.
func (p Profile) Validate() error {
	switch {
	case p.Goal != GoalFTP:
		return fmt.Errorf("goal %q is not supported yet, use %q", p.Goal, GoalFTP)
	case p.MinHours < 2 || p.MaxHours > 20 || p.MinHours > p.MaxHours:
		return errors.New("weekly hours must be a range between 2 and 20, for example 6-8")
	case len(p.Days) < 2:
		return errors.New("choose at least 2 riding days")
	case !slices.Contains(p.Days, p.LongDay):
		return errors.New("the long ride must be on one of your riding days")
	}
	for i, d := range p.Days {
		if slices.Contains(p.Days[:i], d) {
			return fmt.Errorf("%s is listed twice", d)
		}
	}
	if p.Event != nil {
		return p.Event.validate()
	}
	return nil
}

// Day is a day of the week, counted from Monday = 0.
type Day int

var dayNames = [7]string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

func (d Day) String() string { return dayNames[d] }

// ParseDay reads names such as "tue" or "Tuesday".
func ParseDay(s string) (Day, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, n := range dayNames {
		if len(s) >= 3 && strings.HasPrefix(strings.ToLower(time.Weekday((i+1)%7).String()), s) || s == n {
			return Day(i), nil
		}
	}
	return 0, fmt.Errorf("%q is not a day of the week", s)
}

// MarshalJSON writes the short name.
func (d Day) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads a day name.
func (d *Day) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := ParseDay(s)
	*d = v
	return err
}

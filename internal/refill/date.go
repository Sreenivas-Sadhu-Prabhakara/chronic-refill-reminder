package refill

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone.
//
// Every date in this tool is a day on a counter: the day a fill was handed
// over, the day the tablets run out, the day a patient said yes to being
// contacted. A clock or a time zone has no business anywhere near any of them.
// Subtracting two time.Time values that were parsed in different zones is the
// classic way to be one day out on a run-out date, and one day out is the whole
// defect this tool exists to avoid, so the type carries only three numbers.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// ISO is the only format read or written: YYYY-MM-DD, which is what an
// <input type="date"> sends and what a spreadsheet sorts correctly.
const ISO = "2006-01-02"

// NewDate normalises as it builds, so NewDate(2026, 13, 1) is January 2027.
// Callers that need the stricter behaviour use ParseDate, which refuses a day
// that does not exist in its month.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Time is the midnight UTC instant of the day, used only as the engine for
// date arithmetic. It never escapes this package as a time.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Zero reports whether the date was never set. That is a meaningful state and
// not an error: a fill whose start date nobody recorded has no run-out date,
// and the tool says so rather than guessing one.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String renders YYYY-MM-DD, or an empty string for a date that was never set.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format(ISO)
}

// Before, After and Equal compare calendar days.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }
func (d Date) After(o Date) bool  { return d.Time().After(o.Time()) }
func (d Date) Equal(o Date) bool  { return d == o }

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist in its
// month, so 2026-02-30 and 2027-02-29 are errors rather than quietly becoming
// March. An empty string parses to the zero date without complaint, because
// "not recorded" is a legitimate answer from a form.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	// time.Parse normalises an impossible day instead of refusing it, so the
	// only reliable check is to format it back and compare.
	if t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date", raw)
	}
	return fromTime(t), nil
}

// MustParseDate is for tests and for literals in this repository, where a bad
// date is a bug rather than bad input.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// MarshalJSON writes the date as the ISO string the interface expects, and the
// zero date as "" rather than a 0000-00-00 that no date input will accept.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts the ISO string, and also an object with year, month and
// day for a data file written by an older build.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseDate(s)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var shape struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	if shape.Year == 0 && shape.Month == 0 && shape.Day == 0 {
		*d = Date{}
		return nil
	}
	*d = NewDate(shape.Year, shape.Month, shape.Day)
	return nil
}

// Today is the day on this machine, in this machine's own zone. The pharmacy's
// local day is the one the counter runs on.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// DaysBetween counts whole days from a to b, negative when b is earlier. It is
// exact across February in a leap year because it works in days of UTC
// midnight, where every day is the same length.
func DaysBetween(a, b Date) int {
	if a.Zero() || b.Zero() {
		return 0
	}
	return int(b.Time().Sub(a.Time()).Hours() / 24)
}

// AddDays moves a date by whole days.
func AddDays(d Date, days int) Date {
	if d.Zero() {
		return d
	}
	return fromTime(d.Time().AddDate(0, 0, days))
}

// MaxDate is the later of two dates, treating the zero date as no date at all
// rather than as the year nought.
func MaxDate(a, b Date) Date {
	switch {
	case a.Zero():
		return b
	case b.Zero():
		return a
	case b.After(a):
		return b
	default:
		return a
	}
}

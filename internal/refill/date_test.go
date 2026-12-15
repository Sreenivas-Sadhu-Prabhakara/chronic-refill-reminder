package refill

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    Date
		wantErr bool
	}{
		{"an ordinary day", "2026-12-15", NewDate(2026, time.December, 15), false},
		{"an empty string is no date, not an error", "", Date{}, false},
		{"whitespace is also no date", "   ", Date{}, false},
		{"surrounding whitespace is trimmed", " 2026-01-20 ", NewDate(2026, time.January, 20), false},
		{"29 February in a leap year", "2028-02-29", NewDate(2028, time.February, 29), false},
		{"29 February in a common year is refused", "2027-02-29", Date{}, true},
		{"30 February is refused", "2026-02-30", Date{}, true},
		{"31 April is refused", "2026-04-31", Date{}, true},
		{"a century year divisible by 400 is a leap year", "2000-02-29", NewDate(2000, time.February, 29), false},
		{"a century year not divisible by 400 is not", "1900-02-29", Date{}, true},
		{"day/month/year order is refused", "15-12-2026", Date{}, true},
		{"a slashed date is refused", "2026/12/15", Date{}, true},
		{"a month of 13 is refused", "2026-13-01", Date{}, true},
		{"a day of 00 is refused", "2026-12-00", Date{}, true},
		{"words are refused", "next tuesday", Date{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseDate(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ParseDate(%q) = %v, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDate(%q) returned %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseDate(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestDateStringAndZero(t *testing.T) {
	if got := NewDate(2026, time.January, 5).String(); got != "2026-01-05" {
		t.Fatalf("String() = %q, want the leading zeroes", got)
	}
	var unset Date
	if !unset.Zero() || unset.String() != "" {
		t.Fatal("a date that was never set reports Zero and renders empty")
	}
	if NewDate(2026, time.January, 1).Zero() {
		t.Fatal("a real date must not report Zero")
	}
}

// TestDaysBetweenAndAddDays is the arithmetic every run-out date rests on.
func TestDaysBetweenAndAddDays(t *testing.T) {
	cases := []struct {
		from, to string
		want     int
	}{
		{"2026-01-01", "2026-01-01", 0},
		{"2026-01-01", "2026-01-02", 1},
		{"2026-01-02", "2026-01-01", -1},
		{"2026-01-01", "2026-02-01", 31},
		{"2026-02-01", "2026-03-01", 28},
		{"2028-02-01", "2028-03-01", 29}, // a leap year
		{"2026-12-20", "2027-01-19", 30}, // across the new year
		{"2026-01-01", "2027-01-01", 365},
		{"2028-01-01", "2029-01-01", 366},
		// Across the day the clocks change in the places that change them:
		// these are calendar days, not 24-hour periods, so it is still 31.
		{"2026-03-01", "2026-04-01", 31},
		{"2026-10-01", "2026-11-01", 31},
	}
	for _, c := range cases {
		from, to := MustParseDate(c.from), MustParseDate(c.to)
		if got := DaysBetween(from, to); got != c.want {
			t.Errorf("DaysBetween(%s, %s) = %d, want %d", c.from, c.to, got, c.want)
		}
		if got := AddDays(from, c.want); got != to {
			t.Errorf("AddDays(%s, %d) = %s, want %s", c.from, c.want, got, c.to)
		}
	}
	if got := DaysBetween(Date{}, MustParseDate("2026-01-01")); got != 0 {
		t.Errorf("DaysBetween from no date = %d, want 0", got)
	}
	if got := AddDays(Date{}, 10); !got.Zero() {
		t.Errorf("AddDays on no date = %s, want no date", got)
	}
}

func TestMaxDate(t *testing.T) {
	a, b := MustParseDate("2026-01-01"), MustParseDate("2026-02-01")
	if MaxDate(a, b) != b || MaxDate(b, a) != b {
		t.Error("MaxDate returns the later of two days")
	}
	if MaxDate(Date{}, a) != a || MaxDate(a, Date{}) != a {
		t.Error("the zero date is no date at all, not the year nought")
	}
	if !MaxDate(Date{}, Date{}).Zero() {
		t.Error("two absent dates are still absent")
	}
}

func TestDateJSON(t *testing.T) {
	// The interface sends and receives ISO strings.
	raw, err := json.Marshal(MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"2026-12-15"` {
		t.Fatalf("marshalled as %s, want the ISO string", raw)
	}
	raw, err = json.Marshal(Date{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `""` {
		t.Fatalf("an unset date marshalled as %s, want an empty string a date input will accept", raw)
	}

	var got Date
	if err := json.Unmarshal([]byte(`"2026-12-15"`), &got); err != nil {
		t.Fatal(err)
	}
	if got != MustParseDate("2026-12-15") {
		t.Fatalf("unmarshalled to %s", got)
	}
	if err := json.Unmarshal([]byte(`""`), &got); err != nil || !got.Zero() {
		t.Fatalf("an empty string should unmarshal to no date, got %s / %v", got, err)
	}
	// A data file written by an older build holds the three numbers.
	if err := json.Unmarshal([]byte(`{"year":2026,"month":12,"day":15}`), &got); err != nil {
		t.Fatal(err)
	}
	if got != MustParseDate("2026-12-15") {
		t.Fatalf("the object form unmarshalled to %s", got)
	}
	if err := json.Unmarshal([]byte(`"2026-02-30"`), &got); err == nil {
		t.Error("a date that does not exist must be refused on the way in too")
	}
}

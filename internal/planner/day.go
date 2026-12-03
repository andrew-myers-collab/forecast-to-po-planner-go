package planner

import "time"

// Day is a calendar date as a count of days since 1970-01-01.
// Plain integers make week arithmetic and map keys simple.
type Day int

// ParseDay reads a YYYY-MM-DD date.
func ParseDay(s string) (Day, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return 0, err
	}
	return Day(t.Unix() / 86400), nil
}

// MustDay is ParseDay for constants in code and tests.
func MustDay(s string) Day {
	d, err := ParseDay(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Weekday returns 0 for Monday through 6 for Sunday.
func (d Day) Weekday() int {
	// 1970-01-01 was a Thursday (3).
	return ((int(d) % 7) + 7 + 3) % 7
}

func (d Day) String() string {
	return time.Unix(int64(d)*86400, 0).UTC().Format(time.DateOnly)
}

// WindowEnd returns the Monday on or before asOf. The history window ends
// before this day.
func WindowEnd(asOf Day) Day {
	return asOf - Day(asOf.Weekday())
}

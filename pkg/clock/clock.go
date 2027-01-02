// Package clock knows today's date in India, where every building is.
package clock

import (
	"os"
	"strings"
	"time"
)

// India has one time zone and no summer time.
var india = time.FixedZone("IST", 5*3600+1800)

// Clock returns today's date, as midnight UTC like the dates in the database.
type Clock func() time.Time

// Today is the real date.
func Today() time.Time { return DateOf(time.Now()) }

// DateOf is the date in India at a moment.
func DateOf(t time.Time) time.Time {
	y, m, d := t.In(india).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Pretend reads the date from a file, such as "2027-02-10", so that a developer
// can see next month's bills without waiting. It is the real date when path is
// empty, as in production, or when the file is missing or holds no date.
func Pretend(path string) Clock {
	if path == "" {
		return Today
	}
	return func() time.Time {
		raw, err := os.ReadFile(path) //nolint:gosec // the path is a setting, not input
		if err != nil {
			return Today()
		}
		day, err := time.Parse(time.DateOnly, strings.TrimSpace(string(raw)))
		if err != nil {
			return Today()
		}
		return day
	}
}

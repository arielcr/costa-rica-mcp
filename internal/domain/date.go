// Package domain holds the types that every part of the server shares.
package domain

import (
	"cmp"
	"fmt"
	"sync"
	"time"
)

// Date is a calendar day, without a time or a zone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseDate reads a date written as YYYY-MM-DD. Nothing else is accepted,
// because 03/04/2026 means different days to different people.
func ParseDate(s string) (Date, error) {
	// The layout alone already rejects short fields and days that don't exist.
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		// The input isn't echoed: it can be long or hold anything.
		return Date{}, &Error{Kind: KindInvalidInput, Message: "invalid date: use the format YYYY-MM-DD, such as 2026-03-16"}
	}
	return dateIn(t), nil
}

// DateOf returns the date in Costa Rica at the instant t. It is where "today"
// comes from: in UTC it is already tomorrow from 18:00 in San José.
func DateOf(t time.Time) Date {
	return dateIn(t.In(Location()))
}

// dateIn returns the date of t in the zone t already has.
func dateIn(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

var location = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("America/Costa_Rica")
	if err != nil {
		// The binary embeds the zone database, so this is a build mistake.
		panic(fmt.Sprintf("load the Costa Rica time zone (is time/tzdata imported?): %v", err))
	}
	return loc
})

// Location returns the time zone of Costa Rica.
func Location() *time.Location {
	return location()
}

// String returns the date as YYYY-MM-DD.
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// MarshalText writes the date as YYYY-MM-DD.
func (d Date) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText reads a date with the rules of ParseDate.
func (d *Date) UnmarshalText(text []byte) error {
	parsed, err := ParseDate(string(text))
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// AddDays returns the date n days later, or earlier if n is negative.
func (d Date) AddDays(n int) Date {
	return dateIn(d.utc().AddDate(0, 0, n))
}

// Compare returns -1 if d is before o, 1 if it is after and 0 if they are the
// same day.
func (d Date) Compare(o Date) int {
	return cmp.Or(
		cmp.Compare(d.Year, o.Year),
		cmp.Compare(d.Month, o.Month),
		cmp.Compare(d.Day, o.Day),
	)
}

// DaysUntil returns the number of days from d to o, negative if o is earlier.
func (d Date) DaysUntil(o Date) int {
	// Not Sub: a time.Duration overflows after 292 years.
	return int((o.utc().Unix() - d.utc().Unix()) / (24 * 60 * 60))
}

// utc returns midnight of d in UTC, where every day lasts 24 hours.
func (d Date) utc() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

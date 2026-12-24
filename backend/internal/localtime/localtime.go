// Package localtime converts between the wall-clock times providers and
// customers see and the instants the database compares.
package localtime

import (
	"fmt"
	"time"
	_ "time/tzdata" // the production image has no guarantee of system zone data

	"temu.in/backend/internal/models"
)

const (
	Jakarta  = "Asia/Jakarta"
	Makassar = "Asia/Makassar"
	Jayapura = "Asia/Jayapura"

	DateLayout = "2006-01-02"
)

var zones = map[string]*time.Location{}

var labels = map[string]string{Jakarta: "WIB", Makassar: "WITA", Jayapura: "WIT"}

func init() {
	for name := range labels {
		loc, err := time.LoadLocation(name)
		if err != nil {
			panic(fmt.Sprintf("load time zone %s: %v", name, err))
		}
		zones[name] = loc
	}
}

// Valid reports whether name is one of the supported provider time zones.
func Valid(name string) bool { return zones[name] != nil }

// Location returns the zone, or Jakarta for a name that is not supported. The
// database only allows supported names.
func Location(name string) *time.Location {
	if loc := zones[name]; loc != nil {
		return loc
	}
	return zones[Jakarta]
}

// Label returns WIB, WITA or WIT.
func Label(name string) string {
	if l := labels[name]; l != "" {
		return l
	}
	return labels[Jakarta]
}

// Instant combines a calendar date and a wall-clock time in a provider's zone.
// clock follows models.ParseClock, so 24:00 is midnight at the end of the day.
func Instant(date, clock time.Time, zone string) time.Time {
	day := date.Day()
	if clock.Equal(models.EndOfDayClock) {
		day++
	}
	return time.Date(date.Year(), date.Month(), day, clock.Hour(), clock.Minute(), clock.Second(), 0, Location(zone))
}

// Date returns the calendar date of an instant in a zone, as midnight UTC: the
// form in which the application stores dates.
func Date(at time.Time, zone string) time.Time {
	local := at.In(Location(zone))
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

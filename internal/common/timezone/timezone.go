// Package timezone defines the business time zone used to interpret the
// application's zone-less MySQL DATETIME columns.
package timezone

import (
	"time"
	_ "time/tzdata"
)

const (
	// Name is the business time zone. Existing production DATETIME values are
	// stored as wall-clock time in this zone.
	Name = "Asia/Shanghai"
	// SessionValue is the SQL value used to pin each MySQL connection's session
	// time zone. The production server does not load named time-zone tables.
	SessionValue = "'+08:00'"
)

// Location is the business time zone. The embedded time-zone database keeps
// this independent of the host's system time-zone files.
var Location = mustLoadLocation(Name)

func mustLoadLocation(name string) *time.Location {
	location, err := time.LoadLocation(name)
	if err != nil {
		panic("timezone: cannot load " + name + ": " + err.Error())
	}
	return location
}

// Now returns the current time in the business time zone.
func Now() time.Time {
	return time.Now().In(Location)
}

// StartOfDay returns local midnight in the business time zone.
func StartOfDay(at time.Time) time.Time {
	at = at.In(Location)
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, Location)
}

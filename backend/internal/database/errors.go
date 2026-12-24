package database

import "errors"

// IsDeadlock reports whether PostgreSQL stopped a transaction to end a
// deadlock. Running it again is safe and usually succeeds.
func IsDeadlock(err error) bool {
	var state interface{ SQLState() string }
	return errors.As(err, &state) && state.SQLState() == "40P01"
}

// IsOverlap reports whether PostgreSQL refused a row because its time is taken
// (the bookings_no_overlap constraint).
func IsOverlap(err error) bool {
	var state interface{ SQLState() string }
	return errors.As(err, &state) && state.SQLState() == "23P01"
}

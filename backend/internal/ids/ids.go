// Package ids checks identifiers from outside before they reach the database.
package ids

import "github.com/google/uuid"

// Valid reports whether id is a UUID in the one form PostgreSQL and this API
// use. uuid.Parse alone also accepts URNs and braces.
func Valid(id string) bool { return len(id) == 36 && uuid.Validate(id) == nil }

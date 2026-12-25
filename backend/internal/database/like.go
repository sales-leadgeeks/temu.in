package database

import "strings"

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Contains is a LIKE pattern for values that contain what somebody typed.
func Contains(term string) string { return "%" + likeEscaper.Replace(strings.TrimSpace(term)) + "%" }

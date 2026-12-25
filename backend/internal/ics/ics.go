// Package ics writes appointments as iCalendar data (RFC 5545).
package ics

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ContentType of what this package writes.
const ContentType = "text/calendar; charset=utf-8"

const (
	Confirmed = "CONFIRMED"
	Tentative = "TENTATIVE"
	Cancelled = "CANCELLED"
)

// Event is one appointment. Calendars recognise it by its UID, and a version
// with a higher Sequence replaces an older one.
type Event struct {
	UID         string
	Sequence    int
	Updated     time.Time
	Start, End  time.Time
	Status      string
	Summary     string
	Location    string
	Description string
	URL         string
}

// UID names a booking in every calendar.
func UID(bookingID any) string { return fmt.Sprintf("booking-%v@temu.in", bookingID) }

// Sequence grows with every change of a record.
func Sequence(created, updated time.Time) int {
	return max(0, int(updated.Sub(created)/time.Second))
}

// Calendar renders events. A name makes it a calendar to subscribe to rather
// than something to import once.
//
// There is no METHOD: that would make it a message between an organiser and
// guests, which these appointments are not.
func Calendar(name string, events ...Event) []byte {
	var b strings.Builder
	line(&b, "BEGIN:VCALENDAR")
	line(&b, "VERSION:2.0")
	line(&b, "PRODID:-//Temu.in//Booking//ID")
	line(&b, "CALSCALE:GREGORIAN")
	if name != "" {
		line(&b, "X-WR-CALNAME:"+escape(name))
		line(&b, "REFRESH-INTERVAL;VALUE=DURATION:PT1H")
		line(&b, "X-PUBLISHED-TTL:PT1H")
	}
	for _, e := range events {
		line(&b, "BEGIN:VEVENT")
		line(&b, "UID:"+escape(e.UID))
		line(&b, "DTSTAMP:"+utc(e.Updated))
		line(&b, fmt.Sprintf("SEQUENCE:%d", e.Sequence))
		line(&b, "DTSTART:"+utc(e.Start))
		line(&b, "DTEND:"+utc(e.End))
		line(&b, "STATUS:"+e.Status)
		line(&b, "SUMMARY:"+escape(e.Summary))
		if e.Location != "" {
			line(&b, "LOCATION:"+escape(e.Location))
		}
		if e.Description != "" {
			line(&b, "DESCRIPTION:"+escape(e.Description))
		}
		if e.URL != "" {
			line(&b, "URL:"+strings.Map(printable, e.URL))
		}
		line(&b, "END:VEVENT")
	}
	line(&b, "END:VCALENDAR")
	return []byte(b.String())
}

func utc(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

func printable(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

var escaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)

// escape makes text safe as a value: nothing a person typed can start a line of
// its own.
func escape(s string) string {
	return strings.Map(printable, escaper.Replace(strings.ToValidUTF8(s, "")))
}

// line writes one content line, folded after 75 bytes without splitting a
// character.
func line(b *strings.Builder, s string) {
	const limit = 75
	room := limit
	for len(s) > room {
		cut := room
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n ")
		s, room = s[cut:], limit-1
	}
	b.WriteString(s)
	b.WriteString("\r\n")
}

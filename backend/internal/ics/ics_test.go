package ics

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCalendar(t *testing.T) {
	start := time.Date(2030, 1, 8, 10, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	out := string(Calendar("Janji; temu", Event{UID: UID(7), Sequence: 2, Updated: start, Start: start, End: start.Add(time.Hour), Status: Confirmed,
		Summary: "Potong, cuci\r\nEND:VEVENT\nBEGIN:VALARM\x00", Location: `Jl. A\B`, Description: strings.Repeat("é☕", 60), URL: "https://temu.in/bookings/7\r\nX:1"}))
	for _, want := range []string{"X-WR-CALNAME:Janji\\; temu\r\n", "UID:booking-7@temu.in\r\n", "DTSTART:20300108T030000Z\r\n", "DTEND:20300108T040000Z\r\n", "SEQUENCE:2\r\n",
		`SUMMARY:Potong\, cuci\nEND:VEVENT\nBEGIN:VALARM` + "\r\n", `LOCATION:Jl. A\\B` + "\r\n", "URL:https://temu.in/bookings/7X:1\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Count(out, "\r\nEND:VEVENT\r\n") != 1 || strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Error("text broke out of its line")
	}
	for l := range strings.SplitSeq(out, "\r\n") {
		if len(l) > 75 || !utf8.ValidString(l) {
			t.Errorf("line of %d bytes: %q", len(l), l)
		}
	}
	if unfolded := strings.ReplaceAll(out, "\r\n ", ""); !strings.Contains(unfolded, "DESCRIPTION:"+strings.Repeat("é☕", 60)+"\r\n") {
		t.Error("folding changed the text")
	}
	if strings.Contains(string(Calendar("")), "X-WR-CALNAME") {
		t.Error("something to import once has a calendar name")
	}
}

func TestSequence(t *testing.T) {
	created := time.Now()
	if Sequence(created, created) != 0 || Sequence(created, created.Add(-time.Second)) != 0 || Sequence(created, created.Add(time.Hour)) != 3600 {
		t.Error("sequence must grow from 0")
	}
}

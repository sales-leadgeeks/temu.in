package localtime

import (
	"testing"
	"time"

	"temu.in/backend/internal/models"
)

func TestInstant(t *testing.T) {
	date := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	clock := func(s string) time.Time {
		c, err := models.ParseClock(s)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, tt := range []struct{ zone, clock, want string }{
		{Jakarta, "09:00", "2026-12-31T02:00:00Z"},
		{Makassar, "09:00", "2026-12-31T01:00:00Z"},
		{Jayapura, "09:00", "2026-12-31T00:00:00Z"},
		{Jayapura, "00:30", "2026-12-30T15:30:00Z"},
		{Jakarta, "24:00", "2026-12-31T17:00:00Z"},
		{"Mars/Base", "09:00", "2026-12-31T02:00:00Z"},
	} {
		if got := Instant(date, clock(tt.clock), tt.zone).UTC().Format(time.RFC3339); got != tt.want {
			t.Errorf("Instant(%s, %s) = %s, want %s", tt.clock, tt.zone, got, tt.want)
		}
	}
}

func TestDateDependsOnZone(t *testing.T) {
	at := time.Date(2026, 12, 30, 15, 30, 0, 0, time.UTC)
	for zone, want := range map[string]string{Jakarta: "2026-12-30", Makassar: "2026-12-30", Jayapura: "2026-12-31"} {
		if got := Date(at, zone).Format(DateLayout); got != want {
			t.Errorf("Date in %s = %s, want %s", zone, got, want)
		}
	}
}

func TestLabels(t *testing.T) {
	for zone, want := range map[string]string{Jakarta: "WIB", Makassar: "WITA", Jayapura: "WIT", "": "WIB"} {
		if got := Label(zone); got != want {
			t.Errorf("Label(%q) = %s, want %s", zone, got, want)
		}
	}
	if Valid("Europe/London") || !Valid(Makassar) {
		t.Error("only the three Indonesian zones are valid")
	}
}

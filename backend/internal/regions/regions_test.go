package regions

import (
	"testing"

	"temu.in/backend/internal/localtime"
)

func TestCities(t *testing.T) {
	if len(byName) != len(Cities) {
		t.Fatalf("%d cities but %d names", len(Cities), len(byName))
	}
	for _, c := range Cities {
		if c.Province == "" || !localtime.Valid(c.Timezone) {
			t.Errorf("%+v is incomplete", c)
		}
	}
	for name, zone := range map[string]string{"Bandung": localtime.Jakarta, "Denpasar": localtime.Makassar, "Sorong": localtime.Jayapura} {
		if c, ok := Find(name); !ok || c.Timezone != zone {
			t.Errorf("%s = %+v, want %s", name, c, zone)
		}
	}
	if _, ok := Find("bandung"); ok {
		t.Error("names must match exactly")
	}
}

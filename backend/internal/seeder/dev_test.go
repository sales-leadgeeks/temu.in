package seeder

import (
	"errors"
	"os"
	"testing"
	"time"

	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestSeedDevelopmentIsIdempotent(t *testing.T) {
	db := testutil.DB(t)
	counts := func() map[string]int64 {
		out := map[string]int64{}
		for _, table := range []string{"users", "service_providers", "services", "availability_schedules", "bookings", "payments", "reviews"} {
			var n int64
			if err := db.Table(table).Count(&n).Error; err != nil {
				t.Fatal(err)
			}
			out[table] = n
		}
		return out
	}
	now := time.Now()
	if err := SeedDevelopment(db, "development", now); err != nil {
		t.Fatal(err)
	}
	first := counts()
	for table, n := range first {
		if n == 0 {
			t.Errorf("%s is empty after seeding", table)
		}
	}
	if err := SeedDevelopment(db, "development", now.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	for table, n := range counts() {
		if n != first[table] {
			t.Errorf("%s went from %d to %d rows on a second run", table, first[table], n)
		}
	}
}

func TestSeedDevelopmentRefusesOtherEnvironments(t *testing.T) {
	for _, env := range []string{"production", "staging", ""} {
		if err := SeedDevelopment(nil, env, time.Now()); !errors.Is(err, ErrNotDevelopment) {
			t.Errorf("APP_ENV=%q: %v", env, err)
		}
	}
}

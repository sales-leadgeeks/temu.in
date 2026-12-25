package database_test

import (
	"strings"
	"testing"

	"temu.in/backend/internal/testutil"
)

func TestCheckSchema(t *testing.T) {
	db := testutil.EmptyDB(t)
	refuses := func(state, want string) {
		t.Helper()
		if err := db.CheckSchema(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", state, err, want)
		}
	}
	refuses("empty", "is empty")
	if err := db.RunMigrations(); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckSchema(); err != nil {
		t.Errorf("up to date: %v", err)
	}
	if err := db.Exec("UPDATE schema_migrations SET version = version + 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.CheckSchema(); err != nil {
		t.Errorf("a newer schema, as after a rollback of the API: %v", err)
	}
	db.Exec("UPDATE schema_migrations SET dirty = TRUE")
	refuses("half a migration", "failed halfway")
	db.Exec("UPDATE schema_migrations SET dirty = FALSE, version = 5")
	refuses("behind", "at migration 5")
}

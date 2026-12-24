package database_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"temu.in/backend/internal/database"
	"temu.in/backend/internal/testutil"
)

func TestIsDeadlock(t *testing.T) {
	for err, want := range map[error]bool{
		nil: false, errors.New("x"): false, &pgconn.PgError{Code: "23505"}: false,
		&pgconn.PgError{Code: "40P01"}: true, fmt.Errorf("save: %w", &pgconn.PgError{Code: "40P01"}): true,
	} {
		if got := database.IsDeadlock(err); got != want {
			t.Errorf("IsDeadlock(%v) = %v", err, got)
		}
	}
}

func TestPinger(t *testing.T) {
	db := testutil.DB(t)
	if err := database.Pinger(db)(context.Background()); err != nil {
		t.Errorf("ping: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := database.Pinger(db)(cancelled); err == nil {
		t.Error("a cancelled ping succeeded")
	}
	if err := database.Pinger(nil)(context.Background()); err == nil {
		t.Error("no database is ready")
	}
}

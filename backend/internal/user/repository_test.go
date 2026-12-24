package user

import (
	"os"
	"testing"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

// Integration tests run against a per-package Postgres database created by
// testutil (TEST_DATABASE_URL). They must not call t.Parallel().
func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestRepositoryIntegration(t *testing.T) {
	db := testutil.DB(t)
	repo := NewRepository(db)

	u := &models.User{Email: "repo@example.test", Password: "hash", Name: "Repo", Role: "user"}
	if err := repo.Create(u); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got, err := repo.FindByEmail("repo@example.test"); err != nil || got == nil || got.ID != u.ID {
		t.Fatalf("FindByEmail: %+v %v", got, err)
	}
	if got, err := repo.FindByEmail("missing@example.test"); err != nil || got != nil {
		t.Fatalf("FindByEmail missing = %+v %v, want nil, nil", got, err)
	}
	if got, err := repo.FindByID(u.ID); err != nil || got.Email != u.Email {
		t.Fatalf("FindByID: %+v %v", got, err)
	}
	if _, err := repo.FindByID(9999); err == nil {
		t.Fatal("FindByID unknown: expected error")
	}

	t.Run("roles and listing", func(t *testing.T) {
		if err := repo.SetRole(u.ID, "admin"); err != nil {
			t.Fatal(err)
		}
		other := testutil.CreateUser(t, db, "user")
		users, err := repo.ListAll()
		if err != nil || len(users) != 2 {
			t.Fatalf("ListAll: %d %v", len(users), err)
		}
		roles := map[uint]string{}
		for _, lu := range users {
			roles[lu.ID] = lu.Role
			if lu.Password != "" {
				t.Fatal("ListAll must not load password hashes")
			}
		}
		if roles[u.ID] != "admin" || roles[other.ID] != "user" {
			t.Fatalf("roles = %v", roles)
		}
	})
}

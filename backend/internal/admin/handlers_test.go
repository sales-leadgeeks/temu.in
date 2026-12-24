package admin_test

import (
	"fmt"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/admin"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/testutil"
)

type object = map[string]any

func TestAdminEndpoints(t *testing.T) {
	db, _, s := newService(t)
	boss, owner, customer := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	b := testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	engine := gin.New()
	admin.NewHandlers(s, catalog.NewService(db, notification.NewOutbox("https://app.example.test"))).Register(engine.Group("/api", authtest.Stub()))
	call := func(method, path string, payload any, want int) object {
		t.Helper()
		code, body := authtest.Call(t, engine, boss, method, path, payload)
		if code != want {
			t.Errorf("%s %s = %d %v, want %d", method, path, code, body, want)
		}
		return body
	}
	total := func(path string, want float64) {
		t.Helper()
		if page, _ := call("GET", path, nil, 200)["pagination"].(object); page["total"] != want {
			t.Errorf("GET %s: %v, want %v", path, page, want)
		}
	}

	person := fmt.Sprintf("/users/%d", customer.ID)
	total("/users?role=admin", 1)
	total("/users?q="+customer.Email, 1)
	total("/providers?status=approved", 1)
	total("/bookings?provider_id="+p.ID+"&status=confirmed&from=2035-01-01&to=2035-01-31", 1)
	total("/bookings?from=2035-02-01", 0)
	total("/payments", 0)
	total("/notifications?status=dead_letter", 0)
	total("/categories", 9)
	for _, bad := range []string{"/users?role=king", "/providers?status=x", "/bookings?status=x", "/bookings?from=x", "/payments?status=x", "/notifications?status=x", "/audit?from=x"} {
		call("GET", bad, nil, 400)
	}
	for _, missing := range []string{"/users/x", "/users/99999", "/users/99999999999", "/providers/x", "/bookings?provider_id=x", "/providers/00000000-0000-0000-0000-000000000000"} {
		call("GET", missing, nil, 404)
	}

	if u, _ := call("GET", person, nil, 200)["user"].(object); u["email"] != customer.Email || u["password"] != nil {
		t.Errorf("user = %v", u)
	}
	call("PUT", person+"/role", object{"role": "king"}, 400)
	call("PUT", person+"/role", object{"role": "admin"}, 200)
	call("PUT", person+"/role", object{"role": "user"}, 200)
	call("PUT", fmt.Sprintf("/users/%d/role", boss.ID), object{"role": "user"}, 409)
	call("POST", person+"/suspend", object{"reason": " "}, 400)
	call("POST", person+"/suspend", object{"reason": "penipuan"}, 200)
	call("POST", person+"/restore", nil, 200)
	call("POST", person+"/restore", nil, 409)

	business := "/providers/" + p.ID
	call("POST", business+"/decision", object{"decision": "suspend"}, 400) // the owner must be told why
	call("POST", business+"/decision", object{"decision": "approve"}, 409)
	call("POST", business+"/decision", object{"decision": "suspend", "reason": "laporan pelanggan"}, 200)
	if got, _ := call("GET", business, nil, 200)["provider"].(object); got["status"] != "suspended" || got["status_reason"] != "laporan pelanggan" {
		t.Errorf("provider = %v", got)
	}
	call("POST", business+"/decision", object{"decision": "restore"}, 200)

	created, _ := call("POST", "/categories", object{"slug": "musik", "name_id": "Musik", "name_en": "Music", "is_active": true}, 201)["category"].(object)
	call("PUT", fmt.Sprintf("/categories/%v", created["id"]), object{"slug": "musik", "name_id": "Musik", "name_en": "Music", "is_active": false}, 200)
	call("PUT", "/categories/x", object{"slug": "musik", "name_id": "Musik", "name_en": "Music", "is_active": false}, 404)
	call("POST", "/categories", object{"slug": "musik", "name_id": "Musik", "name_en": "Music", "is_active": true}, 409)

	failed := &models.Notification{Type: "password_changed", Template: "password_changed", DeduplicationKey: "k", RecipientEmail: "a@example.test", Subject: "s", Payload: "{}", Status: models.NotificationStatusDeadLetter, NextAttemptAt: &b.CreatedAt}
	if err := db.Create(failed).Error; err != nil {
		t.Fatal(err)
	}
	total("/notifications?status=dead_letter", 1)
	call("POST", fmt.Sprintf("/notifications/%d/retry", failed.ID), nil, 200)
	call("POST", "/notifications/x/retry", nil, 404)

	// Everything above that changed something is in the log.
	entries, _ := call("GET", "/audit?limit=100", nil, 200)["audit"].([]any)
	seen := map[any]bool{}
	for _, e := range entries {
		seen[e.(object)["action"]] = true
	}
	if len(seen) < 7 {
		t.Errorf("the audit log only has %v", seen)
	}
}

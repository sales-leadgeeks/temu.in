package review_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/review"
	"temu.in/backend/internal/testutil"
)

type object = map[string]any

func TestReviewEndpoints(t *testing.T) {
	db := testutil.DB(t)
	owner, customer, stranger, boss := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "admin")
	p := testutil.CreateProvider(t, db, owner.ID)
	b := testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2030-01-07", "09:00", "10:00", models.BookingStatusCompleted)
	engine := gin.New()
	private := engine.Group("/api", authtest.Stub())
	review.NewHandlers(review.NewService(db, notification.NewOutbox("https://app.example.test")), authtest.Providers{DB: db}).
		Register(engine.Group("/api"), private, private.Group("/admin"))
	call := func(user *models.User, method, path string, payload any, want int) object {
		t.Helper()
		code, body := authtest.Call(t, engine, user, method, path, payload)
		if code != want {
			t.Errorf("%s %s = %d %v, want %d", method, path, code, body, want)
		}
		return body
	}

	form := fmt.Sprintf("/bookings/%d/review", b.ID)
	for _, bad := range []object{{}, {"rating": 0}, {"rating": 6}, {"rating": 4.5}, {"rating": 5, "comment": strings.Repeat("a", 2001)}} {
		call(customer, "POST", form, bad, 400)
	}
	call(customer, "POST", "/bookings/x/review", object{"rating": 5}, 404)
	call(stranger, "POST", form, object{"rating": 5}, 404)
	written, _ := call(customer, "POST", form, object{"rating": 4, "comment": " rapi "}, 201)["review"].(object)
	if written["comment"] != "rapi" {
		t.Errorf("review = %v", written)
	}
	call(customer, "POST", form, object{"rating": 5}, 409)

	one := "/reviews/" + written["id"].(string)
	call(stranger, "PUT", one+"/reply", object{"reply": "x"}, 403)
	call(owner, "PUT", "/reviews/x/reply", object{"reply": "x"}, 404)
	call(owner, "PUT", one+"/reply", object{"reply": strings.Repeat("a", 1001)}, 400)
	call(owner, "PUT", one+"/reply", object{"reply": "Terima kasih"}, 200)

	public, own := "/providers/"+p.ID+"/reviews", "/providers/"+p.ID+"/own-reviews"
	if list := call(nil, "GET", public+"?rating=4", nil, 200); len(list["reviews"].([]any)) != 1 || list["rating_avg"] != 4.0 {
		t.Errorf("public list = %v", list)
	}
	call(nil, "GET", public+"?rating=9", nil, 400)
	call(stranger, "GET", own, nil, 403)

	call(boss, "POST", "/admin"+one+"/moderate", object{}, 400)
	call(boss, "POST", "/admin"+one+"/moderate", object{"hide": true, "reason": "menghina"}, 200)
	if list := call(nil, "GET", public, nil, 200); len(list["reviews"].([]any)) != 0 || list["rating_count"] != 0.0 {
		t.Errorf("a hidden review is still public: %v", list)
	}
	call(boss, "GET", "/admin/reviews?status=x", nil, 400)
	call(boss, "GET", "/admin/reviews?rating=x", nil, 400)
	if list := call(boss, "GET", "/admin/reviews?status=hidden", nil, 200); list["reviews"].([]any)[0].(object)["hidden_reason"] != "menghina" {
		t.Errorf("hidden reviews = %v", list)
	}

	// The owner still sees the reviews while the business is offline.
	db.Model(p).Update("is_active", false)
	call(nil, "GET", public, nil, 404)
	call(owner, "GET", own, nil, 200)
}

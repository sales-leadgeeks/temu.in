package inbox_test

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/inbox"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestInbox(t *testing.T) {
	db := testutil.DB(t)
	user, other := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	add := func(owner *models.User, kind, status string) uint {
		n := &models.Notification{Type: kind, Template: kind, Channel: "email", DeduplicationKey: kind + status + owner.Email, RecipientEmail: owner.Email, Subject: kind, Locale: "id",
			Payload: `{"link":"https://app.example.test/bookings/7?a=1","business_name":"Salon","date":"2030-01-07","start_time":"09:00","zone":"WIB"}`, Status: status,
			NextAttemptAt: new(time.Now()), UserID: &owner.ID}
		if err := db.Create(n).Error; err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	first := add(user, models.NotificationTypeBookingConfirmationCustomer, models.NotificationStatusSent)
	add(user, models.NotificationTypeBookingReminderCustomer, models.NotificationStatusSuppressed)
	add(user, models.NotificationTypeBookingExpired, models.NotificationStatusDeadLetter)
	add(user, models.NotificationTypeReviewRequest, models.NotificationStatusSkipped) // no longer applies
	add(user, models.NotificationTypePasswordReset, models.NotificationStatusPending) // carries a secret link
	foreign := add(other, models.NotificationTypeBookingExpired, models.NotificationStatusSent)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	inbox.NewHandlers(db).Register(engine.Group("/", authtest.Stub()))
	call := func(u *models.User, method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if u != nil {
			authtest.As(req, u.ID, u.Role)
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		var out map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out
	}

	code, body := call(user, "GET", "/notifications", "")
	list, _ := body["notifications"].([]any)
	if code != 200 || len(list) != 3 || body["unread"] != 3.0 {
		t.Fatalf("inbox = %d %v", code, body)
	}
	oldest := list[2].(map[string]any)
	if oldest["title"] != "Booking dikonfirmasi: Salon" || oldest["when"] != "Senin, 7 Januari 2030, 09:00 WIB" || oldest["link"] != "/bookings/7?a=1" || oldest["is_read"] != false {
		t.Errorf("item = %v", oldest)
	}
	// The reader's language now, not the one of the email.
	db.Model(user).Update("locale", "en")
	if _, body := call(user, "GET", "/notifications?limit=1&page=3", ""); body["notifications"].([]any)[0].(map[string]any)["title"] != "Booking confirmed: Salon" {
		t.Errorf("English inbox = %v", body)
	}

	ids, _ := json.Marshal(map[string]any{"ids": []uint{first, foreign}})
	if code, body := call(user, "POST", "/notifications/read", string(ids)); code != 200 || body["unread"] != 2.0 {
		t.Errorf("mark one = %d %v", code, body)
	}
	if _, body := call(other, "GET", "/notifications", ""); body["unread"] != 1.0 {
		t.Error("somebody else's notification was marked as read")
	}
	if code, body := call(user, "POST", "/notifications/read", "{}"); code != 200 || body["unread"] != 0.0 {
		t.Errorf("mark all = %d %v", code, body)
	}
	for _, tc := range []struct{ method, path string }{{"GET", "/notifications"}, {"POST", "/notifications/read"}} {
		if code, _ := call(nil, tc.method, tc.path, "{}"); code != 401 {
			t.Errorf("%s %s without signing in = %d", tc.method, tc.path, code)
		}
	}
	if code, _ := call(user, "POST", "/notifications/read", "x"); code != 400 {
		t.Errorf("bad body = %d", code)
	}
}

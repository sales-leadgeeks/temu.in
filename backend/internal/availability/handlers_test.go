package availability

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

type lookup struct{ db *gorm.DB }

func (l lookup) GetProvider(id string) (*models.ServiceProvider, error) {
	var p models.ServiceProvider
	return &p, l.db.First(&p, "id = ?", id).Error
}

func (l lookup) GetService(id string) (*models.Service, error) {
	var s models.Service
	return &s, l.db.First(&s, "id = ?", id).Error
}

type api struct {
	t               *testing.T
	engine          *gin.Engine
	owner, stranger *models.User
	admin           *models.User
	provider        *models.ServiceProvider
	service         *models.Service
}

// newAPI serves the real handlers on Saturday 5 January 2030, 23:00 UTC, which
// is already Sunday the 6th for the provider in Jakarta.
func newAPI(t *testing.T) *api {
	db := testutil.DB(t)
	a := &api{t: t, engine: gin.New(), owner: testutil.CreateUser(t, db, "user"), stranger: testutil.CreateUser(t, db, "user"), admin: testutil.CreateUser(t, db, "admin")}
	a.provider = testutil.CreateProvider(t, db, a.owner.ID)
	a.service = testutil.CreateService(t, db, a.provider.ID, 60, 0)
	svc := NewService(NewRepository(db)).WithClock(func() time.Time { return time.Date(2030, 1, 5, 23, 0, 0, 0, time.UTC) })
	NewHandlers(svc, lookup{db}, lookup{db}).Register(a.engine.Group("/api"), func(c *gin.Context) {
		var u *models.User
		switch c.GetHeader("X-User") {
		case "owner":
			u = a.owner
		case "stranger":
			u = a.stranger
		case "admin":
			u = a.admin
		default:
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Set(auth.UserContextKey, &auth.Claims{UserID: u.ID, Role: u.Role})
	})
	return a
}

func (a *api) call(user, method, path string, body string) (int, map[string]any) {
	a.t.Helper()
	req := httptest.NewRequest(method, "/api/providers/"+a.provider.ID+path, strings.NewReader(body))
	req.Header.Set("X-User", user)
	res := httptest.NewRecorder()
	a.engine.ServeHTTP(res, req)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

func TestAvailabilityEndpoints(t *testing.T) {
	a := newAPI(t)
	if code, _ := a.call("owner", "POST", "/schedules", `{"day_of_week":0,"start_time":"09:00","end_time":"12:00"}`); code != 201 {
		t.Fatalf("create schedule: %d", code)
	}
	query := "?serviceId=" + a.service.ID
	// Without a date: today in the provider's zone, which is Sunday.
	code, body := a.call("", "GET", "/availability"+query, "")
	if code != 200 || body["date"] != "2030-01-06" || body["timezone_label"] != "WIB" || len(body["slots"].([]any)) != 3 {
		t.Fatalf("slots = %d %v", code, body)
	}
	code, body = a.call("", "GET", "/availability/days"+query+"&from=2030-01-06&to=2030-01-13", "")
	days, _ := body["days"].([]any)
	if code != 200 || len(days) != 8 {
		t.Fatalf("days = %d %v", code, body)
	}
	for i, want := range []float64{3, 0, 0, 0, 0, 0, 0, 3} {
		if got := days[i].(map[string]any)["free_slots"]; got != want {
			t.Errorf("day %d has %v free slots, want %v", i, got, want)
		}
	}
	for path, want := range map[string]int{
		"/availability": 400, "/availability" + query + "&date=6-1-2030": 400,
		"/availability?serviceId=00000000-0000-0000-0000-000000000000":      404,
		"/availability/days" + query + "&from=2030-01-10&to=2030-01-09":     400,
		"/availability/days" + query + "&from=2030-01-01&to=2030-12-31":     400,
		"/availability/days" + query + "&from=2030-01-01&to=not-a-date":     400,
		"/availability/days?serviceId=00000000-0000-0000-0000-000000000000": 404,
	} {
		if code, body := a.call("", "GET", path, ""); code != want || body["code"] == nil {
			t.Errorf("GET %s = %d %v, want %d with an error code", path, code, body, want)
		}
	}
}

func TestScheduleAndExceptionEndpoints(t *testing.T) {
	a := newAPI(t)
	for _, kind := range []struct{ path, key, valid, changed string }{
		{"/schedules", "schedule", `{"day_of_week":1,"start_time":"09:00","end_time":"17:00"}`, `{"day_of_week":2,"start_time":"10:00","end_time":"24:00","is_available":false}`},
		{"/exceptions", "exception", `{"date":"2030-01-08","reason":"libur"}`, `{"date":"2030-01-09","start_time":"10:00","end_time":"11:00","is_available":true}`},
	} {
		t.Run(kind.key, func(t *testing.T) {
			for user, want := range map[string]int{"": 401, "stranger": 403, "owner": 201, "admin": 201} {
				if code, _ := a.call(user, "POST", kind.path, kind.valid); code != want {
					t.Errorf("create as %q = %d, want %d", user, code, want)
				}
			}
			_, body := a.call("owner", "GET", kind.path, "")
			list := body[kind.key+"s"].([]any)
			if len(list) != 2 {
				t.Fatalf("list = %v", body)
			}
			item := kind.path + "/" + list[0].(map[string]any)["id"].(string)
			if code, _ := a.call("stranger", "PUT", item, kind.changed); code != 403 {
				t.Errorf("update as a stranger = %d", code)
			}
			code, body := a.call("owner", "PUT", item, kind.changed)
			if got := body[kind.key].(map[string]any); code != 200 || got["start_time"] != "10:00" {
				t.Errorf("update = %d %v", code, body)
			}
			if code, _ := a.call("stranger", "DELETE", item, ""); code != 403 {
				t.Errorf("delete as a stranger = %d", code)
			}
			if code, _ := a.call("owner", "DELETE", item, ""); code != 200 {
				t.Errorf("delete = %d", code)
			}
			for _, method := range []string{"PUT", "DELETE"} {
				if code, body := a.call("owner", method, item, kind.changed); code != 404 || body["code"] != "not_found" {
					t.Errorf("%s after delete = %d %v", method, code, body)
				}
			}
		})
	}
	for _, bad := range []struct{ path, body string }{
		{"/schedules", `{"day_of_week":7,"start_time":"09:00","end_time":"10:00"}`},
		{"/schedules", `{"day_of_week":1,"start_time":"10:00","end_time":"09:00"}`},
		{"/schedules", `{"day_of_week":1,"start_time":"ab:cd","end_time":"09:00"}`},
		{"/exceptions", `{"date":"08/01/2030"}`},
		{"/exceptions", `{"date":"2030-01-08","start_time":"10:00"}`},
		{"/exceptions", `{"date":"2030-01-08","is_available":true}`},
		{"/exceptions", `{"date":"2030-01-08","start_time":"11:00","end_time":"10:00"}`},
	} {
		if code, _ := a.call("owner", "POST", bad.path, bad.body); code != 400 {
			t.Errorf("POST %s %s = %d, want 400", bad.path, bad.body, code)
		}
	}
	if code, body := a.call("owner", "GET", "/exceptions?start_date=nope", ""); code != 400 {
		t.Errorf("bad range = %d %v", code, body)
	}
}

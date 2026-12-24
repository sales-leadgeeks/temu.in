package availability

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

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
	hours           string // path of the first person's week
	service         *models.Service
}

// newAPI serves the real handlers on Saturday 5 January 2030, 23:00 UTC, which
// is already Sunday the 6th for the provider in Jakarta.
func newAPI(t *testing.T) *api {
	db := testutil.DB(t)
	a := &api{t: t, engine: gin.New(), owner: testutil.CreateUser(t, db, "user"), stranger: testutil.CreateUser(t, db, "user"), admin: testutil.CreateUser(t, db, "admin")}
	a.provider = testutil.CreateProvider(t, db, a.owner.ID)
	a.service = testutil.CreateService(t, db, a.provider.ID, 60, 0)
	a.hours = "/staff/" + testutil.FirstStaff(t, db, a.provider.ID).ID + "/hours"
	svc := NewService(db).WithClock(func() time.Time { return time.Date(2030, 1, 5, 23, 0, 0, 0, time.UTC) })
	NewHandlers(svc, lookup{db}, lookup{db}).Register(a.engine.Group("/api"), a.engine.Group("/api", authtest.Stub()))
	return a
}

func (a *api) call(user, method, path string, body string) (int, map[string]any) {
	a.t.Helper()
	req := httptest.NewRequest(method, "/api/providers/"+a.provider.ID+path, strings.NewReader(body))
	if u := map[string]*models.User{"owner": a.owner, "stranger": a.stranger, "admin": a.admin}[user]; u != nil {
		authtest.As(req, u.ID, u.Role)
	}
	res := httptest.NewRecorder()
	a.engine.ServeHTTP(res, req)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

func TestAvailabilityEndpoints(t *testing.T) {
	a := newAPI(t)
	if code, _ := a.call("owner", "PUT", a.hours, `{"hours":[{"day_of_week":0,"start_time":"09:00","end_time":"12:00"}]}`); code != 200 {
		t.Fatalf("set hours: %d", code)
	}
	query := "?service_id=" + a.service.ID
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
		"/availability?service_id=00000000-0000-0000-0000-000000000000":      404,
		"/availability/days" + query + "&from=2030-01-10&to=2030-01-09":      400,
		"/availability/days" + query + "&from=2030-01-01&to=2030-12-31":      400,
		"/availability/days" + query + "&from=2030-01-01&to=not-a-date":      400,
		"/availability/days?service_id=00000000-0000-0000-0000-000000000000": 404,
	} {
		if code, body := a.call("", "GET", path, ""); code != want || body["code"] == nil {
			t.Errorf("GET %s = %d %v, want %d with an error code", path, code, body, want)
		}
	}
}

func TestOpeningHours(t *testing.T) {
	a := newAPI(t)
	week := `{"hours":[{"day_of_week":2,"start_time":"13:00","end_time":"24:00"},{"day_of_week":2,"start_time":"09:00","end_time":"12:00"},{"day_of_week":1,"start_time":"08:00","end_time":"10:00"}]}`
	for user, want := range map[string]int{"": 401, "stranger": 403, "admin": 200, "owner": 200} {
		if code, body := a.call(user, "PUT", a.hours, week); code != want {
			t.Errorf("set as %q = %d %v, want %d", user, code, body, want)
		}
	}
	_, body := a.call("owner", "GET", a.hours, "")
	raw, _ := json.Marshal(body["hours"])
	if want := `[{"day_of_week":1,"end_time":"10:00","start_time":"08:00"},{"day_of_week":2,"end_time":"12:00","start_time":"09:00"},{"day_of_week":2,"end_time":"24:00","start_time":"13:00"}]`; string(raw) != want {
		t.Errorf("hours = %s", raw)
	}
	for name, bad := range map[string]string{
		"day":       `{"hours":[{"day_of_week":7,"start_time":"09:00","end_time":"10:00"}]}`,
		"backwards": `{"hours":[{"day_of_week":1,"start_time":"10:00","end_time":"09:00"}]}`,
		"words":     `{"hours":[{"day_of_week":1,"start_time":"ab:cd","end_time":"09:00"}]}`,
		"overlap":   `{"hours":[{"day_of_week":1,"start_time":"09:00","end_time":"12:00"},{"day_of_week":1,"start_time":"11:00","end_time":"13:00"}]}`,
		"missing":   `{}`,
	} {
		if code, _ := a.call("owner", "PUT", a.hours, bad); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if _, body := a.call("owner", "GET", a.hours, ""); len(body["hours"].([]any)) != 3 {
		t.Errorf("a refused week changed the hours: %v", body)
	}
	if code, body := a.call("owner", "PUT", a.hours, `{"hours":[]}`); code != 200 || len(body["hours"].([]any)) != 0 {
		t.Errorf("closing all week = %d %v", code, body)
	}
}

func TestExceptions(t *testing.T) {
	a := newAPI(t)
	week := []string{}
	for day := range 7 {
		week = append(week, fmt.Sprintf(`{"day_of_week":%d,"start_time":"09:00","end_time":"12:00"}`, day))
	}
	if code, body := a.call("owner", "PUT", a.hours, `{"hours":[`+strings.Join(week, ",")+`]}`); code != 200 {
		t.Fatal(code, body)
	}
	add := func(body string) string {
		t.Helper()
		code, out := a.call("owner", "POST", "/exceptions", body)
		if code != 201 {
			t.Fatalf("add %s = %d %v", body, code, out)
		}
		return out["exceptions"].([]any)[0].(map[string]any)["id"].(string)
	}
	free := func(date string) float64 {
		t.Helper()
		_, body := a.call("", "GET", "/availability/days?service_id="+a.service.ID+"&from="+date+"&to="+date, "")
		return body["days"].([]any)[0].(map[string]any)["free_slots"].(float64)
	}

	add(`{"date":"2030-01-08","end_date":"2030-01-10","reason":"libur"}`)
	add(`{"date":"2030-01-11","start_time":"10:00","end_time":"11:00"}`)
	extra := add(`{"date":"2030-01-12","start_time":"13:00","end_time":"15:00","is_available":true}`)
	for date, want := range map[string]float64{"2030-01-07": 3, "2030-01-08": 0, "2030-01-09": 0, "2030-01-10": 0, "2030-01-11": 2, "2030-01-12": 5} {
		if got := free(date); got != want {
			t.Errorf("%s has %v free slots, want %v", date, got, want)
		}
	}
	_, body := a.call("owner", "GET", "/exceptions?limit=2", "")
	first := body["exceptions"].([]any)[0].(map[string]any)
	if _, timed := first["start_time"]; first["date"] != "2030-01-08" || timed || body["pagination"].(map[string]any)["total"] != 5.0 {
		t.Errorf("list = %v", body)
	}
	if code, _ := a.call("stranger", "DELETE", "/exceptions/"+extra, ""); code != 403 {
		t.Errorf("delete as a stranger = %d", code)
	}
	if code, _ := a.call("owner", "DELETE", "/exceptions/"+extra, ""); code != 200 || free("2030-01-12") != 3 {
		t.Errorf("delete = %d", code)
	}
	for _, id := range []string{extra, "x"} {
		if code, _ := a.call("owner", "DELETE", "/exceptions/"+id, ""); code != 404 {
			t.Errorf("delete %s again = %d", id, code)
		}
	}
	for _, bad := range []string{
		`{"date":"08/01/2030"}`, `{"date":"2030-01-05"}`, `{"date":"2033-01-08"}`, `{"date":"2030-01-08","end_date":"2030-01-07"}`, `{"date":"2030-01-08","end_date":"2030-12-07"}`,
		`{"date":"2030-01-08","end_date":"x"}`, `{"date":"2030-01-08","start_time":"10:00"}`, `{"date":"2030-01-08","is_available":true}`, `{"date":"2030-01-08","start_time":"11:00","end_time":"10:00"}`,
	} {
		if code, _ := a.call("owner", "POST", "/exceptions", bad); code != 400 {
			t.Errorf("POST %s = %d, want 400", bad, code)
		}
	}
	for month := 2; month <= 6; month++ {
		if code, _ := a.call("owner", "POST", "/exceptions", fmt.Sprintf(`{"date":"2030-%02d-01","end_date":"2030-%02d-28"}`, month, month+2)); code != 201 {
			t.Fatalf("month %d = %d", month, code)
		}
	}
	if code, body := a.call("owner", "POST", "/exceptions", `{"date":"2031-01-01","end_date":"2031-03-28"}`); code != 409 || body["code"] != "too_many_exceptions" {
		t.Errorf("the limit does not hold: %d %v", code, body)
	}
	for _, path := range []string{"/staff/x/hours", "/staff/00000000-0000-0000-0000-000000000000/hours"} {
		if code, _ := a.call("owner", "PUT", path, `{"hours":[]}`); code != 404 {
			t.Errorf("PUT %s = %d, want 404", path, code)
		}
	}
	if code, _ := a.call("owner", "POST", "/exceptions", `{"date":"2030-01-20","staff_id":"00000000-0000-0000-0000-000000000000"}`); code != 404 {
		t.Errorf("exception for a stranger = %d, want 404", code)
	}
	if code, _ := a.call("owner", "GET", "/exceptions?from=nope", ""); code != 400 {
		t.Errorf("bad date = %d", code)
	}
}

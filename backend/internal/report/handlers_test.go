package report_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/report"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestReportEndpoints(t *testing.T) {
	w := scenario(t)
	engine := gin.New()
	private := engine.Group("/api", authtest.Stub())
	report.NewHandlers(report.NewService(w.DB).WithClock(w.Clock.Now), authtest.Providers{DB: w.DB}).Register(private, private.Group("/admin"))
	mine, stranger := "/providers/"+w.Provider.ID, testutil.CreateUser(t, w.DB, "user")
	span := "?from=" + testworld.Today + "&to=" + testworld.NextWeek

	for path, key := range map[string]string{mine + "/analytics" + span: "analytics", mine + "/customers?q=user": "customers", "/admin/overview" + span: "overview"} {
		if code, body := authtest.Call(t, engine, w.Owner, "GET", path, nil); code != 200 || body[key] == nil {
			t.Errorf("GET %s = %d %v", path, code, body)
		}
	}
	// Without a range: the last thirty days of the business.
	if _, body := authtest.Call(t, engine, w.Owner, "GET", mine+"/analytics", nil); body["to"] != testworld.Today || body["from"] != "2029-12-09" {
		t.Errorf("default range = %v to %v", body["from"], body["to"])
	}
	for _, bad := range []string{"?from=x", "?from=2030-02-01&to=2030-01-01", "?from=2029-01-01&to=2030-06-01"} {
		for _, path := range []string{mine + "/analytics", mine + "/export/bookings", mine + "/export/earnings", "/admin/overview"} {
			if code, _ := authtest.Call(t, engine, w.Owner, "GET", path+bad, nil); code != 400 {
				t.Errorf("GET %s%s = %d, want 400", path, bad, code)
			}
		}
	}
	for _, path := range []string{"/analytics", "/customers", "/export/bookings", "/export/earnings"} {
		if code, _ := authtest.Call(t, engine, stranger, "GET", mine+path, nil); code != 403 {
			t.Errorf("a stranger reads %s: %d", path, code)
		}
	}
	for path, name := range map[string]string{"/export/bookings": "20300107-20300114.csv", "/export/earnings": "20300107-20300114.csv"} {
		req := httptest.NewRequest("GET", "/api"+mine+path+span+"&locale=en", nil)
		authtest.As(req, w.Owner.ID, w.Owner.Role)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		if res.Code != 200 || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/csv") || !strings.Contains(res.Header().Get("Content-Disposition"), name) || strings.Count(res.Body.String(), "\n") < 3 {
			t.Errorf("%s = %d %v", path, res.Code, res.Header())
		}
	}
}

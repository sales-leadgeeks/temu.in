package audit_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestMiddlewareRecordsWhatAdministratorsChange(t *testing.T) {
	db := testutil.DB(t)
	admin := testutil.CreateUser(t, db, "admin")
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(authtest.Stub(), audit.Middleware(db))
	handler := func(status int, target string) gin.HandlerFunc {
		return func(c *gin.Context) {
			if target == "" || auth.RecordAsAdmin(c, target) {
				c.Status(status)
			}
		}
	}
	engine.PUT("/providers/:id", handler(200, "provider:1"))
	engine.GET("/providers/:id", handler(200, "provider:1"))  // only looked
	engine.POST("/providers/:id", handler(500, "provider:1")) // may have changed something
	engine.DELETE("/providers/:id", handler(200, ""))         // the administrator's own
	call := func(method string, ctx context.Context) int {
		req := httptest.NewRequest(method, "/providers/7", nil).WithContext(ctx)
		authtest.As(req, admin.ID, admin.Role)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		return res.Code
	}
	for _, method := range []string{"PUT", "GET", "POST", "DELETE"} {
		call(method, context.Background())
	}
	// A client that has gone away must not keep the action out of the log.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	call("PUT", gone)
	var entries []models.AdminAudit
	if err := db.Order("id").Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Action != "PUT /providers/:id" || entries[0].Target != "provider:1" || entries[0].Details != "/providers/7 (200)" || entries[0].ActorID != admin.ID || entries[1].Details != "/providers/7 (500)" {
		t.Fatalf("audit log = %+v", entries)
	}
	// Without a record there is no action.
	if err := db.Exec("ALTER TABLE admin_audits RENAME TO admin_audits_away").Error; err != nil {
		t.Fatal(err)
	}
	if code := call("PUT", context.Background()); code != 500 {
		t.Errorf("an action that could not be recorded went through: %d", code)
	}
	if err := db.Exec("ALTER TABLE admin_audits_away RENAME TO admin_audits").Error; err != nil {
		t.Fatal(err)
	}
	if err := audit.Record(db, 999, "x", "y", ""); err == nil {
		t.Error("an action without an actor was recorded")
	}
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/providers/7", nil)) // anonymous: refused before
}

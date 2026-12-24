package audit_test

import (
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
			if target != "" {
				c.Set(auth.ActingAsAdminKey, target)
			}
			c.Status(status)
		}
	}
	engine.PUT("/providers/:id", handler(200, "provider:1"))
	engine.GET("/providers/:id", handler(200, "provider:1"))  // only looked
	engine.POST("/providers/:id", handler(409, "provider:1")) // refused
	engine.DELETE("/providers/:id", handler(200, ""))         // the administrator's own
	for _, method := range []string{"PUT", "GET", "POST", "DELETE"} {
		req := httptest.NewRequest(method, "/providers/7", nil)
		authtest.As(req, admin.ID, admin.Role)
		engine.ServeHTTP(httptest.NewRecorder(), req)
	}
	var entries []models.AdminAudit
	if err := db.Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != "PUT /providers/:id" || entries[0].Target != "provider:1" || entries[0].Details != "/providers/7" || entries[0].ActorID != admin.ID {
		t.Fatalf("audit log = %+v", entries)
	}
	if err := audit.Record(db, 999, "x", "y", ""); err == nil {
		t.Error("an action without an actor was recorded")
	}
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/providers/7", nil)) // anonymous: refused before
}

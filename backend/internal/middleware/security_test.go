package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
)

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	for _, https := range []bool{true, false} {
		engine := gin.New()
		engine.Use(SecurityHeaders(https))
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, httptest.NewRequest("GET", "/missing", nil))
		for _, name := range []string{"X-Content-Type-Options", "X-Frame-Options", "Content-Security-Policy", "Referrer-Policy", "Cache-Control"} {
			if res.Header().Get(name) == "" {
				t.Errorf("no %s", name)
			}
		}
		if got := res.Header().Get("Strict-Transport-Security") != ""; got != https {
			t.Errorf("Strict-Transport-Security sent = %v with https = %v", got, https)
		}
	}
}

func TestCleanInput(t *testing.T) {
	engine := gin.New()
	engine.Use(CleanInput())
	engine.GET("/*path", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	for target, want := range map[string]int{"/a?q=jalan+raya": 204, "/a?q=%C3%A9": 204, "/a?q=%00": 400, "/a?q=%FF": 400, "/%00": 400, "/%FF": 400, "/a?q=x&r=%00": 400} {
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, httptest.NewRequest("GET", target, nil))
		if res.Code != want {
			t.Errorf("GET %s = %d, want %d", target, res.Code, want)
		}
	}
}

func TestBodyLimitPerRoute(t *testing.T) {
	engine := gin.New()
	engine.Use(BodyLimit(10, map[string]int64{"/photos": 100}))
	read := func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			apierr.Respond(c, ErrTooLarge)
			return
		}
		c.Status(http.StatusNoContent)
	}
	engine.POST("/form", read)
	engine.POST("/photos", read)
	for _, tc := range []struct {
		path     string
		size     int
		declared bool
		want     int
	}{{"/form", 10, true, 204}, {"/form", 11, true, 413}, {"/form", 11, false, 413}, {"/photos", 100, true, 204}, {"/photos", 101, false, 413}} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(strings.Repeat("a", tc.size)))
		if !tc.declared {
			req.ContentLength = -1
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("%d bytes to %s (declared %v) = %d, want %d", tc.size, tc.path, tc.declared, res.Code, tc.want)
		}
	}
}

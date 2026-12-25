package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/config"
	"temu.in/backend/internal/telemetry"
	"temu.in/backend/internal/worker"
)

func newEngine(t *testing.T, appEnv string) *gin.Engine {
	t.Helper()
	cfg := &config.Config{DataEncryptionKey: "data-key", AppEnv: appEnv, JWTSecret: "x", AllowedOrigins: []string{"https://app.example.test"}, RateLimitRequests: 5, RateLimitWindow: time.Minute,
		S3Endpoint: "https://s3.example.test", S3Bucket: "b"}
	engine, _, err := build(cfg, nil, nil, telemetry.NewMetrics())
	if err != nil {
		t.Fatal(err)
	}
	engine.GET("/panic", func(*gin.Context) { panic("boom") })
	engine.POST("/echo", func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return engine
}

func do(engine *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestEveryResponseIsHardened(t *testing.T) {
	engine := newEngine(t, "production")
	w := do(engine, httptest.NewRequest("GET", "/nope", nil))
	if w.Code != 404 || !strings.Contains(w.Body.String(), `"code":"not_found"`) {
		t.Fatalf("unknown route: %d %s", w.Code, w.Body)
	}
	for header, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Cache-Control": "no-store",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'", "Strict-Transport-Security": "max-age=31536000; includeSubDomains"} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Error("no request ID")
	}
	if dev := do(newEngine(t, "development"), httptest.NewRequest("GET", "/nope", nil)); dev.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS over plain HTTP would break local development")
	}
	if w := do(engine, httptest.NewRequest("GET", "/panic", nil)); w.Code != 500 || strings.Contains(w.Body.String(), "boom") {
		t.Errorf("panic: %d %s", w.Code, w.Body)
	}
}

// Photos are larger than anything else; every other route keeps the low limit.
func TestPhotoUploadsMayBeLarger(t *testing.T) {
	engine := newEngine(t, "test")
	post := func(path string, size int) int {
		return do(engine, httptest.NewRequest("POST", path, strings.NewReader(strings.Repeat("x", size)))).Code
	}
	const photos = "/api/providers/x/photos"
	if code := post(photos, 5<<20); code != http.StatusUnauthorized {
		t.Errorf("5 MB photo: %d, want 401 (not refused for its size)", code)
	}
	if code := post(photos, 11<<20); code != http.StatusRequestEntityTooLarge {
		t.Errorf("11 MB photo: %d", code)
	}
	if code := post("/api/providers/x/services", 2<<20); code != http.StatusRequestEntityTooLarge {
		t.Errorf("2 MB service: %d", code)
	}
}

// PostgreSQL refuses these bytes; the caller has to get a 400, not a 500.
func TestTextTheDatabaseCannotStoreIsRefused(t *testing.T) {
	engine := newEngine(t, "test")
	for _, path := range []string{"/api/providers?q=%00", "/api/providers?q=%ff", "/api/providers/%00"} {
		if w := do(engine, httptest.NewRequest("GET", path, nil)); w.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d", path, w.Code)
		}
	}
	login := `{"email":"a@example.test","password":"x\u0000y"}`
	if w := do(engine, httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(login))); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_json") {
		t.Errorf("NUL in a body = %d %s", w.Code, w.Body)
	}
}

func TestBodyLimit(t *testing.T) {
	engine := newEngine(t, "test")
	big := strings.Repeat("x", maxBody+1)
	if w := do(engine, httptest.NewRequest("POST", "/echo", strings.NewReader(big))); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("declared length: %d", w.Code)
	}
	chunked := httptest.NewRequest("POST", "/echo", io.MultiReader(strings.NewReader(big)))
	chunked.ContentLength = -1
	if w := do(engine, chunked); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("unknown length: %d", w.Code)
	}
	if w := do(engine, httptest.NewRequest("POST", "/echo", strings.NewReader("ok"))); w.Code != http.StatusNoContent {
		t.Errorf("small body: %d", w.Code)
	}
}

func TestLimitsCannotBeBypassedWithAHeader(t *testing.T) {
	engine := newEngine(t, "test")
	blocked := 0
	for i := range 10 {
		req := httptest.NewRequest("GET", "/api/openapi.yaml", nil)
		req.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('0'+i)))
		if do(engine, req).Code == http.StatusTooManyRequests {
			blocked++
		}
	}
	if blocked != 5 {
		t.Errorf("%d of 10 requests blocked, want 5", blocked)
	}
	// Probes and the payment gateway are never limited.
	for range 10 {
		if w := do(engine, httptest.NewRequest("GET", "/api/health/live", nil)); w.Code != 200 {
			t.Fatalf("probe: %d", w.Code)
		}
		if w := do(engine, httptest.NewRequest("POST", "/api/payments/webhook", strings.NewReader("{"))); w.Code != 400 {
			t.Fatalf("webhook: %d", w.Code)
		}
	}
}

func TestCORS(t *testing.T) {
	engine := newEngine(t, "test")
	preflight := func(origin string) string {
		req := httptest.NewRequest("OPTIONS", "/api/bookings", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		return do(engine, req).Header().Get("Access-Control-Allow-Origin")
	}
	if got := preflight("https://app.example.test"); got != "https://app.example.test" {
		t.Errorf("own origin: %q", got)
	}
	if got := preflight("https://evil.example.test"); got != "" {
		t.Errorf("foreign origin: %q", got)
	}
}

// SIGTERM must not cut off a customer in the middle of a booking.
func TestShutdownDrainsRequestsAndJobs(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, jobStarted := make(chan struct{}), make(chan struct{})
	var jobDone atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	})
	job := worker.Job{Name: "slow", Interval: time.Hour, Run: func(context.Context) error {
		close(jobStarted)
		time.Sleep(200 * time.Millisecond)
		jobDone.Store(true)
		return nil
	}}
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, listener, handler, []worker.Job{job}, nil, nil) }()

	answer := make(chan string, 1)
	go func() {
		res, err := http.Get("http://" + listener.Addr().String())
		if err != nil {
			answer <- err.Error()
			return
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		answer <- string(body)
	}()
	<-started
	<-jobStarted
	stop()
	if got := <-answer; got != "done" {
		t.Errorf("open request ended with %q", got)
	}
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
	if !jobDone.Load() {
		t.Error("the running job was abandoned")
	}
	if _, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second); err == nil {
		t.Error("still accepting connections")
	}
}

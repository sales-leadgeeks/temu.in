package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/config"
)

func TestRegisterAllHasNoDuplicateRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	cfg := &config.Config{DataEncryptionKey: "data-key", JWTSecret: "test-secret"}

	register(t, engine, cfg, nil, nil)

	seen := make(map[string]struct{})
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := seen[key]; exists {
			t.Fatalf("duplicate route registered: %s", key)
		}
		seen[key] = struct{}{}
	}
}

func TestHealthReadyWithNilDependencies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	register(t, engine, &config.Config{DataEncryptionKey: "data-key", JWTSecret: "test-secret"}, nil, nil)

	for _, path := range []string{"/health/ready", "/api/health/ready"} {
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("%s: got status %d, want 200", path, res.Code)
		}
		if body := res.Body.String(); !strings.Contains(body, `"status":"ok"`) || !strings.Contains(body, `"checks":{}`) {
			t.Fatalf("%s: unexpected body %s", path, body)
		}
	}
}

func TestOpenAPISpecIsServed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	register(t, engine, &config.Config{DataEncryptionKey: "data-key", JWTSecret: "test-secret"}, nil, nil)

	res := httptest.NewRecorder()
	engine.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/openapi.yaml", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", res.Code)
	}
	if ct := res.Header().Get("Content-Type"); ct != "application/yaml; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	if !strings.HasPrefix(res.Body.String(), "openapi: 3.0.3") {
		t.Fatalf("body does not look like the spec: %.60q", res.Body.String())
	}
}

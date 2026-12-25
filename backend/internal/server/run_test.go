package server

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"temu.in/backend/internal/config"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// The whole process: it starts, answers, shows its metrics on the private port
// only, and stops on SIGTERM.
func TestRun(t *testing.T) {
	testutil.DB(t)
	port, private := freePort(t), freePort(t)
	cfg := &config.Config{AppEnv: "test", Port: port, DatabaseURL: testutil.URL(t), RedisURL: "redis://127.0.0.1:1", JWTSecret: "x", DataEncryptionKey: "y",
		MidtransBaseURL: "http://127.0.0.1:1", S3Endpoint: "http://127.0.0.1:1", S3Bucket: "x", S3AccessKey: "x", S3SecretKey: "x", AllowedOrigins: []string{"http://localhost"}, RateLimitRequests: 100, RateLimitWindow: time.Minute, BookingHold: 30 * time.Minute,
		MetricsAddr: fmt.Sprintf("127.0.0.1:%d", private), TracesEndpoint: "http://127.0.0.1:1"}
	stopped := make(chan error, 1)
	go func() { stopped <- Run(cfg) }()

	get := func(port int, path string) (int, string) {
		res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
		if err != nil {
			return 0, ""
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if status, _ := get(port, "/health/live"); status == 200 {
			break
		}
		select {
		case err := <-stopped:
			t.Fatalf("stopped at once: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("not listening")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status, _ := get(port, "/api/categories"); status != 200 {
		t.Errorf("categories = %d", status)
	}
	if status, body := get(private, "/metrics"); status != 200 || !strings.Contains(body, `route="/api/categories"`) || !strings.Contains(body, "temu_cache_up 0") {
		t.Errorf("metrics = %d", status)
	}
	if status, _ := get(port, "/metrics"); status != 404 {
		t.Errorf("metrics on the public port = %d", status)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("stopped with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still running after SIGTERM")
	}
}

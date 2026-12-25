package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

var rule = Rule{Name: "test", Limit: 3, Window: time.Minute}

func newLimiter(t *testing.T) (*Limiter, *miniredis.Miniredis) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { client.Close() })
	return New(client), mr
}

func allowed(l *Limiter, subject string, n int) (out int) {
	for range n {
		if l.Hit(context.Background(), rule, subject).Allowed {
			out++
		}
	}
	return out
}

func TestLimitAndWindow(t *testing.T) {
	l, mr := newLimiter(t)
	if got := allowed(l, "a", 5); got != 3 {
		t.Fatalf("%d of 5 allowed, want 3", got)
	}
	if got := allowed(l, "b", 1); got != 1 {
		t.Fatal("subjects share a counter")
	}
	r := l.Hit(context.Background(), rule, "a")
	if r.Allowed || r.RetryAfter <= 0 || r.RetryAfter > time.Minute {
		t.Fatalf("over the limit: %+v", r)
	}
	mr.FastForward(time.Minute + time.Second)
	if got := allowed(l, "a", 1); got != 1 {
		t.Fatal("the window did not end")
	}
	l.Reset(context.Background(), rule, "a")
	if got := allowed(l, "a", 5); got != 3 {
		t.Fatalf("after a reset %d allowed, want 3", got)
	}
}

// A counter without an expiry (left behind by the old INCR then EXPIRE pair)
// must not lock a client out for ever.
func TestCounterAlwaysExpires(t *testing.T) {
	l, mr := newLimiter(t)
	if err := mr.Set("rl:test:a", "99"); err != nil {
		t.Fatal(err)
	}
	if l.Hit(context.Background(), rule, "a").Allowed {
		t.Fatal("count was lost")
	}
	if mr.TTL("rl:test:a") <= 0 {
		t.Fatal("the counter still never expires")
	}
}

func TestFallsBackWhenRedisIsDown(t *testing.T) {
	l, mr := newLimiter(t)
	mr.Close()
	if got := allowed(l, "a", 5); got != 3 {
		t.Fatalf("%d of 5 allowed without Redis, want 3", got)
	}
	now := time.Now().Add(2 * time.Minute)
	l.now = func() time.Time { return now }
	if got := allowed(l, "a", 1); got != 1 {
		t.Fatal("the in-process window did not end")
	}
	if none := New(nil); allowed(none, "a", 5) != 3 {
		t.Fatal("a nil client must count in process")
	}
}

func TestConcurrentHits(t *testing.T) {
	for name, l := range map[string]*Limiter{"redis": func() *Limiter { l, _ := newLimiter(t); return l }(), "local": New(nil)} {
		var ok atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { ok.Add(int32(allowed(l, "a", 1))) })
		}
		wg.Wait()
		if ok.Load() != 3 {
			t.Errorf("%s: %d of 50 parallel requests allowed, want 3", name, ok.Load())
		}
	}
}

func TestPerIPUsesTheTrustedAddress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	run := func(trusted []string) (blocked int) {
		engine := gin.New()
		if err := engine.SetTrustedProxies(trusted); err != nil {
			t.Fatal(err)
		}
		engine.Use(New(nil).PerIP(rule, func(r *http.Request) bool { return r.URL.Path == "/skip" }))
		engine.GET("/:x", func(c *gin.Context) { c.Status(200) })
		for i := range 10 {
			req := httptest.NewRequest("GET", "/x", nil)
			req.RemoteAddr = "10.0.0.1:1234"
			req.Header.Set("X-Forwarded-For", "203.0.113."+string(rune('0'+i)))
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			if w.Code == http.StatusTooManyRequests {
				blocked++
				if w.Header().Get("Retry-After") == "" {
					t.Error("429 without Retry-After")
				}
			}
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("GET", "/skip", nil))
		if w.Code != 200 {
			t.Error("skipped path was limited")
		}
		return blocked
	}
	if got := run(nil); got != 7 {
		t.Errorf("a client that spoofs X-Forwarded-For was blocked %d times, want 7", got)
	}
	if got := run([]string{"10.0.0.0/8"}); got != 0 {
		t.Errorf("clients behind a trusted proxy share one counter (%d blocked)", got)
	}
}

// One IPv6 customer has more addresses than a limit could ever count.
func TestClientIsANetworkWithIPv6(t *testing.T) {
	for address, want := range map[string]string{
		"203.0.113.9:1":            "203.0.113.9",
		"[::ffff:203.0.113.9]:1":   "203.0.113.9",
		"[2001:db8:1:2::1]:1":      "2001:db8:1:2::/64",
		"[2001:db8:1:2:a:b:c:d]:1": "2001:db8:1:2::/64",
		"[2001:db8:1:3::1]:1":      "2001:db8:1:3::/64",
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request.RemoteAddr = address
		if got := Client(c); got != want {
			t.Errorf("%s = %q, want %q", address, got, want)
		}
	}
}

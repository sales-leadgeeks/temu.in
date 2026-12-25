// Package ratelimit counts requests in fixed windows, shared by all replicas
// through Redis. When Redis does not answer, each process counts on its own:
// limits become looser, never absent.
package ratelimit

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"temu.in/backend/internal/apierr"
)

// ErrLimited is the answer to a request over its limit.
var ErrLimited = apierr.New(http.StatusTooManyRequests, "rate_limited", "too many requests, please wait a moment")

// Rule allows Limit hits per Window. Name separates counters.
type Rule struct {
	Name   string
	Limit  int
	Window time.Duration
}

type Result struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

const (
	redisTimeout = 150 * time.Millisecond
	// redisPause keeps requests from waiting for a dead Redis one by one.
	redisPause = 5 * time.Second
	// maxLocalKeys bounds memory while Redis is down.
	maxLocalKeys = 100_000
)

// hit increments a counter and sets its expiry in one step, so a crash between
// the two cannot leave a counter that never expires.
var hit = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  ttl = tonumber(ARGV[1])
end
return {n, ttl}`)

type counter struct {
	n   int
	end time.Time
}

type Limiter struct {
	redis *redis.Client
	now   func() time.Time

	mu        sync.Mutex
	local     map[string]counter
	skipUntil time.Time
}

// New accepts a nil client: everything is then counted in process.
func New(client *redis.Client) *Limiter {
	return &Limiter{redis: client, now: time.Now, local: map[string]counter{}}
}

func key(rule Rule, subject string) string { return "rl:" + rule.Name + ":" + subject }

// Hit counts one request of subject against rule.
func (l *Limiter) Hit(ctx context.Context, rule Rule, subject string) Result {
	k := key(rule, subject)
	n, ttl, ok := l.hitRedis(ctx, k, rule.Window)
	if !ok {
		n, ttl = l.hitLocal(k, rule.Window)
	}
	return Result{Allowed: n <= rule.Limit, Remaining: max(0, rule.Limit-n), RetryAfter: ttl}
}

// Reset clears a counter, for example after a successful login.
func (l *Limiter) Reset(ctx context.Context, rule Rule, subject string) {
	k := key(rule, subject)
	l.mu.Lock()
	delete(l.local, k)
	l.mu.Unlock()
	if l.useRedis() {
		ctx, cancel := context.WithTimeout(ctx, redisTimeout)
		defer cancel()
		_ = l.redis.Del(ctx, k).Err() // the window ends by itself
	}
}

func (l *Limiter) useRedis() bool {
	if l.redis == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.now().Before(l.skipUntil)
}

func (l *Limiter) hitRedis(ctx context.Context, k string, window time.Duration) (int, time.Duration, bool) {
	if !l.useRedis() {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), redisTimeout)
	defer cancel()
	out, err := hit.Run(ctx, l.redis, []string{k}, window.Milliseconds()).Int64Slice()
	if err != nil || len(out) != 2 {
		slog.WarnContext(ctx, "rate limiter falls back to in-process counters", "error", err)
		l.mu.Lock()
		l.skipUntil = l.now().Add(redisPause)
		l.mu.Unlock()
		return 0, 0, false
	}
	return int(out[0]), time.Duration(out[1]) * time.Millisecond, true
}

func (l *Limiter) hitLocal(k string, window time.Duration) (int, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.local) >= maxLocalKeys {
		for old, c := range l.local {
			if !c.end.After(now) {
				delete(l.local, old)
			}
		}
		if len(l.local) >= maxLocalKeys {
			clear(l.local)
		}
	}
	c := l.local[k]
	if !c.end.After(now) {
		c = counter{end: now.Add(window)}
	}
	c.n++
	l.local[k] = c
	return c.n, c.end.Sub(now)
}

// Check counts a request and writes the 429 answer when it is over the limit.
func (l *Limiter) Check(c *gin.Context, rule Rule, subject string) bool {
	r := l.Hit(c.Request.Context(), rule, subject)
	c.Header("X-RateLimit-Limit", strconv.Itoa(rule.Limit))
	c.Header("X-RateLimit-Remaining", strconv.Itoa(r.Remaining))
	if r.Allowed {
		return true
	}
	seconds := int((r.RetryAfter + time.Second - 1) / time.Second)
	c.Header("Retry-After", strconv.Itoa(seconds))
	apierr.Respond(c, ErrLimited.WithDetails(gin.H{"retry_after_seconds": seconds}))
	return false
}

// PerIP limits every request of a client address, except those skip accepts.
func (l *Limiter) PerIP(rule Rule, skip func(*http.Request) bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if skip != nil && skip(c.Request) {
			c.Next()
			return
		}
		if l.Check(c, rule, Client(c)) {
			c.Next()
		}
	}
}

// Client names who a request came from. With IPv6 one connection owns 2^64
// addresses and can use a new one for every request, so the network counts.
func Client(c *gin.Context) string {
	ip, err := netip.ParseAddr(c.ClientIP())
	if err != nil {
		return c.ClientIP()
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	network, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return ip.String()
	}
	return network.String()
}

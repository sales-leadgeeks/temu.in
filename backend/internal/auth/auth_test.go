package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) {
	auth.HashCost = bcrypt.MinCost
	os.Exit(testutil.Main(m))
}

const (
	email    = "budi@example.test"
	password = "kopi-tubruk-panas"
)

type env struct {
	t      *testing.T
	db     *gorm.DB
	svc    *auth.Service
	engine *gin.Engine
	mu     sync.Mutex
	t0     time.Time
}

func (e *env) now() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.t0 }
func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.t0 = e.t0.Add(d)
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, db: testutil.DB(t), t0: time.Now()}
	e.svc = auth.NewService(e.db, notification.NewOutbox("https://app.example.test"), auth.Config{Secret: "test-secret", RefreshTTL: 48 * time.Hour}).WithClock(e.now)
	e.engine = newEngine(e)
	return e
}

func newEngine(e *env) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	auth.NewHandler(e.svc, ratelimit.New(nil), true).RegisterRoutes(engine.Group("/api/auth"))
	who := func(c *gin.Context) {
		claims, _ := auth.ClaimsFromContext(c)
		c.JSON(200, gin.H{"id": claims.UserID, "role": claims.Role})
	}
	engine.GET("/who", e.svc.Middleware(), who)
	engine.GET("/admin", e.svc.Middleware(), auth.RequireRole(models.RoleAdmin), who)
	return engine
}

func decode(w *httptest.ResponseRecorder) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

type response struct {
	code   int
	body   map[string]any
	cookie *http.Cookie
}

func (r response) token() string { s, _ := r.body["token"].(string); return s }

func (e *env) post(path string, payload any, cookie *http.Cookie, bearer string) response {
	e.t.Helper()
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/auth"+path, bytes.NewReader(raw))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	out := response{code: w.Code}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.RefreshCookie {
			out.cookie = c
		}
	}
	return out
}

func (e *env) get(path, bearer string) int {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w.Code
}

func (e *env) register() response {
	e.t.Helper()
	r := e.post("/register", map[string]string{"email": email, "password": password, "name": "Budi"}, nil, "")
	if r.code != 200 {
		e.t.Fatalf("register: %d %v", r.code, r.body)
	}
	return r
}

var linkToken = regexp.MustCompile(`token=([\w-]+)`)

// mailedToken reads the newest link of a type from the outbox.
func (e *env) mailedToken(kind string) string {
	e.t.Helper()
	var payload string
	if err := e.db.Model(&models.Notification{}).Where("type = ?", kind).Order("id DESC").Limit(1).Pluck("payload::text", &payload).Error; err != nil {
		e.t.Fatal(err)
	}
	m := linkToken.FindStringSubmatch(payload)
	if m == nil {
		e.t.Fatalf("no %s link in %q", kind, payload)
	}
	return m[1]
}

func TestSignInLifecycle(t *testing.T) {
	e := newEnv(t)
	r := e.register()
	c := r.cookie
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/auth" || c.MaxAge < 47*3600 {
		t.Fatalf("cookie = %+v; want HttpOnly, Secure, Strict, scoped to /api/auth and living as long as configured", c)
	}
	user := r.body["user"].(map[string]any)
	if user["email"] != email || user["is_verified"] != false || user["role"] != "user" {
		t.Fatalf("user = %v", user)
	}
	if code := e.get("/who", r.token()); code != 200 {
		t.Fatalf("access token rejected: %d", code)
	}
	if dup := e.post("/register", map[string]string{"email": " BUDI@Example.test ", "password": password, "name": "B"}, nil, ""); dup.code != 409 && dup.code != 400 {
		t.Fatalf("same mailbox registered twice: %d", dup.code)
	}

	for _, bad := range []map[string]string{{"email": email, "password": "salah-sekali"}, {"email": "nobody@example.test", "password": password}} {
		if r := e.post("/login", bad, nil, ""); r.code != 401 || r.body["code"] != "bad_credentials" {
			t.Fatalf("login %v: %d %v", bad, r.code, r.body)
		}
	}
	login := e.post("/login", map[string]string{"email": "Budi@EXAMPLE.test", "password": password}, nil, "")
	if login.code != 200 {
		t.Fatalf("login with different case: %d %v", login.code, login.body)
	}
	refreshed := e.post("/refresh", nil, login.cookie, "")
	if refreshed.code != 200 || refreshed.cookie.Value == login.cookie.Value || refreshed.body["user"] == nil {
		t.Fatalf("refresh: %d %v", refreshed.code, refreshed.body)
	}
	if none := e.post("/refresh", nil, nil, ""); none.code != 401 {
		t.Fatalf("refresh without a cookie: %d", none.code)
	}
	out := e.post("/logout", nil, refreshed.cookie, "")
	if out.code != 200 || out.cookie == nil || out.cookie.MaxAge >= 0 || out.cookie.Path != "/api/auth" {
		t.Fatalf("logout: %d, cookie %+v", out.code, out.cookie)
	}
	// Signing out ends the access token too, not only the cookie.
	if code := e.get("/who", refreshed.token()); code != 401 {
		t.Fatalf("access token after logout: %d", code)
	}
	if r := e.post("/refresh", nil, refreshed.cookie, ""); r.code != 401 {
		t.Fatalf("refresh after logout: %d", r.code)
	}
	if code := e.get("/who", r.token()); code != 200 {
		t.Fatalf("logout on one device ended another: %d", code)
	}
}

func TestSessionLivesAsLongAsConfigured(t *testing.T) {
	e := newEnv(t) // 48 hours
	r := e.register()
	e.advance(47 * time.Hour)
	if code := e.get("/who", r.token()); code != 401 {
		t.Fatalf("access token outlived its 15 minutes: %d", code)
	}
	r = e.post("/refresh", nil, r.cookie, "")
	if r.code != 200 {
		t.Fatalf("refresh after 47 hours: %d", r.code)
	}
	e.advance(49 * time.Hour)
	if r = e.post("/refresh", nil, r.cookie, ""); r.code != 401 {
		t.Fatalf("refresh after the session expired: %d", r.code)
	}
}

func TestReusedRefreshTokenEndsTheSession(t *testing.T) {
	e := newEnv(t)
	stolen := e.register().cookie
	current := e.post("/refresh", nil, stolen, "")

	// A second tab that was a moment slower is not theft.
	e.advance(5 * time.Second)
	if r := e.post("/refresh", nil, stolen, ""); r.code != 200 {
		t.Fatalf("second tab: %d %v", r.code, r.body)
	}
	e.advance(time.Minute)
	if r := e.post("/refresh", nil, stolen, ""); r.code != 401 {
		t.Fatalf("stolen token: %d", r.code)
	}
	// The thief and the owner share the family, so both are out.
	if r := e.post("/refresh", nil, current.cookie, ""); r.code != 401 {
		t.Fatalf("the family survived the reuse: %d", r.code)
	}
	if code := e.get("/who", current.token()); code != 401 {
		t.Fatalf("access token of the revoked family: %d", code)
	}
	var reason string
	e.db.Model(&models.Session{}).Pluck("revoked_reason", &reason)
	if reason != auth.RevokedReuse {
		t.Fatalf("revoked because of %q", reason)
	}
}

func TestConcurrentTabsStaySignedIn(t *testing.T) {
	e := newEnv(t)
	cookie := e.register().cookie
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if r := e.post("/refresh", nil, cookie, ""); r.code != 200 {
				t.Errorf("tab was signed out: %d %v", r.code, r.body)
			}
		})
	}
	wg.Wait()
}

func TestPasswordReset(t *testing.T) {
	e := newEnv(t)
	r := e.register()
	known := e.post("/forgot-password", map[string]string{"email": "BUDI@example.test"}, nil, "")
	unknown := e.post("/forgot-password", map[string]string{"email": "ghost@example.test"}, nil, "")
	if known.code != 200 || unknown.code != 200 || known.body["message"] != unknown.body["message"] {
		t.Fatalf("answers differ: %v and %v", known, unknown)
	}
	token := e.mailedToken(models.NotificationTypePasswordReset)
	var stored int64
	e.db.Model(&models.UserToken{}).Where("token_hash = ?", token).Count(&stored)
	if stored != 0 {
		t.Fatal("the token is stored in plain text")
	}
	reset := func(password string) response {
		return e.post("/reset-password", map[string]string{"token": token, "password": password}, nil, "")
	}
	if weak := reset("password123"); weak.code != 400 || weak.body["code"] != "password_too_common" {
		t.Fatalf("weak password: %d %v", weak.code, weak.body)
	}

	// A weak attempt does not use the link up; of many good ones, one wins.
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if reset("teh-botol-dingin").code == 200 {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("the reset link worked %d times", won.Load())
	}
	if code := e.get("/who", r.token()); code != 401 {
		t.Fatalf("old session survived the reset: %d", code)
	}
	if r := e.post("/refresh", nil, r.cookie, ""); r.code != 401 {
		t.Fatalf("old refresh token survived the reset: %d", r.code)
	}
	if r := e.post("/login", map[string]string{"email": email, "password": password}, nil, ""); r.code != 401 {
		t.Fatalf("old password: %d", r.code)
	}
	if r := e.post("/login", map[string]string{"email": email, "password": "teh-botol-dingin"}, nil, ""); r.code != 200 {
		t.Fatalf("new password: %d", r.code)
	}

	if err := e.svc.ForgotPassword(context.Background(), email); err != nil {
		t.Fatal(err)
	}
	token = e.mailedToken(models.NotificationTypePasswordReset)
	e.advance(61 * time.Minute)
	if r := reset("teh-botol-dingin"); r.code != 400 || r.body["code"] != "token_invalid" {
		t.Fatalf("expired link: %d %v", r.code, r.body)
	}
}

func TestEmailVerification(t *testing.T) {
	e := newEnv(t)
	r := e.register()
	first := e.mailedToken(models.NotificationTypeEmailVerification)
	if res := e.post("/resend-verification", nil, nil, ""); res.code != 401 {
		t.Fatalf("anonymous resend: %d", res.code)
	}
	if res := e.post("/resend-verification", nil, nil, r.token()); res.code != 200 {
		t.Fatalf("resend: %d %v", res.code, res.body)
	}
	second := e.mailedToken(models.NotificationTypeEmailVerification)
	if first == second {
		t.Fatal("resend sent the same token")
	}
	verify := func(token string) response {
		return e.post("/verify-email", map[string]string{"token": token}, nil, "")
	}
	if res := verify(e.mailedToken(models.NotificationTypeEmailVerification) + "x"); res.code != 400 {
		t.Fatalf("unknown token: %d", res.code)
	}
	if res := verify(first); res.code != 200 {
		t.Fatalf("the first email still works until one is used: %d %v", res.code, res.body)
	}
	for _, used := range []string{first, second} {
		if res := verify(used); res.code != 400 {
			t.Fatalf("used or obsolete token: %d", res.code)
		}
	}
	var u models.User
	e.db.First(&u)
	if !u.IsVerified {
		t.Fatal("account is still unverified")
	}
	if res := e.post("/resend-verification", nil, nil, r.token()); res.code != 409 {
		t.Fatalf("resend after verifying: %d", res.code)
	}

	// Links expire, and a token of one kind does not work as another.
	e.db.Model(&u).Update("is_verified", false)
	_ = e.svc.ResendVerification(context.Background(), u.ID)
	late := e.mailedToken(models.NotificationTypeEmailVerification)
	if res := e.post("/reset-password", map[string]string{"token": late, "password": password}, nil, ""); res.code != 400 {
		t.Fatalf("verification token used as a reset token: %d", res.code)
	}
	e.advance(25 * time.Hour)
	if res := verify(late); res.code != 400 {
		t.Fatalf("day-old token: %d", res.code)
	}
	mails := func() (n int64) { e.db.Model(&models.Notification{}).Count(&n); return n }
	before := mails()
	e.db.Exec("UPDATE notifications SET status = 'sent', created_at = ?", e.now().Add(-364*24*time.Hour))
	e.db.Exec("UPDATE notifications SET created_at = created_at - INTERVAL '2 days' WHERE id = (SELECT MIN(id) FROM notifications)")
	if err := e.svc.Housekeep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if after := mails(); before < 2 || after != before-1 {
		t.Errorf("messages after a year: %d of %d are left", after, before)
	}
	var left int64
	e.db.Model(&models.UserToken{}).Count(&left)
	if left != 0 {
		t.Fatalf("%d expired tokens kept", left)
	}
}

func TestRoleAndSuspensionApplyAtOnce(t *testing.T) {
	e := newEnv(t)
	r := e.register()
	if code := e.get("/admin", r.token()); code != 403 {
		t.Fatalf("user on an admin route: %d", code)
	}
	e.db.Model(&models.User{}).Where("email = ?", email).Update("role", models.RoleAdmin)
	if code := e.get("/admin", r.token()); code != 200 {
		t.Fatalf("promoted with the same token: %d", code)
	}
	e.db.Model(&models.User{}).Where("email = ?", email).Updates(map[string]any{"role": models.RoleUser, "suspended_at": time.Now()})
	if code := e.get("/who", r.token()); code != 401 {
		t.Fatalf("suspended with a valid token: %d", code)
	}
	if res := e.post("/refresh", nil, r.cookie, ""); res.code != 401 {
		t.Fatalf("suspended refresh: %d", res.code)
	}
	if res := e.post("/login", map[string]string{"email": email, "password": password}, nil, ""); res.code != 403 || res.body["code"] != "account_suspended" {
		t.Fatalf("suspended login: %d %v", res.code, res.body)
	}
	if res := e.post("/login", map[string]string{"email": email, "password": "tebakan-saja"}, nil, ""); res.code != 401 {
		t.Fatalf("a stranger learns about the suspension: %d", res.code)
	}
}

func TestForgedAccessTokens(t *testing.T) {
	e := newEnv(t)
	valid := e.register().token()
	other := auth.NewService(e.db, notification.NewOutbox(""), auth.Config{Secret: "another-secret"})
	var u models.User
	e.db.First(&u)
	forged, err := other.StartSession(context.Background(), &u, auth.Device{})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ".")
	unsigned := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + parts[1] + "."
	for name, token := range map[string]string{"empty": "", "garbage": "abc", "other secret": forged.Access, "alg none": unsigned, "cut signature": parts[0] + "." + parts[1] + "."} {
		if code := e.get("/who", token); code != 401 {
			t.Errorf("%s: %d", name, code)
		}
	}
	req := httptest.NewRequest("GET", "/who", nil)
	req.Header.Set("Authorization", "Basic "+valid)
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Errorf("wrong scheme: %d", w.Code)
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	e := newEnv(t)
	e.register()
	try := func(password string) int {
		return e.post("/login", map[string]string{"email": email, "password": password}, nil, "").code
	}
	for range 9 {
		try("salah-salah-terus")
	}
	if code := try(password); code != 200 {
		t.Fatalf("tenth attempt with the right password: %d", code)
	}
	var limited atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if try("salah-salah-terus") == 429 {
				limited.Add(1)
			}
		})
	}
	wg.Wait()
	if limited.Load() != 20 {
		t.Fatalf("%d of 30 parallel guesses were blocked, want 20", limited.Load())
	}
	if code := try(password); code != 429 {
		t.Fatalf("right password while blocked: %d", code)
	}
}

func TestCheckPassword(t *testing.T) {
	for password, want := range map[string]error{
		"pendek-ya": auth.ErrPasswordShort, strings.Repeat("ab", 40): auth.ErrPasswordLong,
		"password123": auth.ErrPasswordCommon, "Password2026!!": auth.ErrPasswordCommon, "1234567890": auth.ErrPasswordCommon,
		"aaaaaaaaaaaa": auth.ErrPasswordCommon, "abcdefghijkl": auth.ErrPasswordCommon, "bismillah123": auth.ErrPasswordCommon,
		"Indonesia1945": auth.ErrPasswordCommon, "nurhaliza99!": auth.ErrPasswordCommon,
		"kopi-tubruk-panas": nil, "x7#Qp!m2Vz": nil, "langit biru di atas": nil,
	} {
		if err := auth.CheckPassword(password, "nurhaliza@example.test"); !errors.Is(err, want) {
			t.Errorf("CheckPassword(%q) = %v, want %v", password, err, want)
		}
	}
}

func TestOldHashesAreUpgradedAtLogin(t *testing.T) {
	e := newEnv(t)
	e.register()
	auth.HashCost = bcrypt.MinCost + 1
	defer func() { auth.HashCost = bcrypt.MinCost }()
	if r := e.post("/login", map[string]string{"email": email, "password": password}, nil, ""); r.code != 200 {
		t.Fatal(r.code)
	}
	var u models.User
	e.db.First(&u)
	if cost, _ := bcrypt.Cost([]byte(u.Password)); cost != bcrypt.MinCost+1 {
		t.Fatalf("hash cost is still %d", cost)
	}
}

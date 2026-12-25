package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/config"
	"temu.in/backend/internal/fakegoogle"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/storage/fakes3"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/openapi"
)

// Integration tests run the fully wired router against a per-package Postgres
// database (testutil, TEST_DATABASE_URL). They must not call t.Parallel().
func TestMain(m *testing.M) {
	auth.HashCost = 4
	os.Exit(testutil.Main(m))
}

const testSecret = "router-test-secret"

func register(t *testing.T, engine *gin.Engine, cfg *config.Config, db *gorm.DB, cache *redis.Client) *Router {
	t.Helper()
	if cfg.S3Endpoint == "" {
		cfg.S3Endpoint, cfg.S3Region, cfg.S3Bucket = fakes3.New(t), "us-east-1", "test"
		cfg.S3AccessKey, cfg.S3SecretKey = "key", "secret"
	}
	if cfg.AppEnv == "" {
		cfg.AppEnv = "test"
	}
	app, err := New(engine, cfg, db, cache, nil)
	if err != nil {
		t.Fatal(err)
	}
	app.RegisterAll()
	return app
}

type object = map[string]any

// api drives the whole router. Every answer is checked against the OpenAPI
// document, and done collects the operations that succeeded.
type api struct {
	t       *testing.T
	db      *gorm.DB
	engine  *gin.Engine
	app     *Router
	gateway *fakemidtrans.Server
	spec    *specValidator
	done    map[string]bool

	owner, customer, stranger, admin *models.User
	provider                         *models.ServiceProvider
	service                          *models.Service
	tokens                           map[uint]string
}

func newAPI(t *testing.T) *api {
	t.Helper()
	db := testutil.DB(t)
	cache, _ := testutil.Redis(t)
	gin.SetMode(gin.TestMode)
	a := &api{t: t, db: db, engine: gin.New(), spec: newSpecValidator(t, openapi.Spec), done: map[string]bool{}, tokens: map[uint]string{}}
	a.gateway = fakemidtrans.New(fakemidtrans.Config{ServerKey: "sk", SignatureKey: "sig"})
	server := httptest.NewServer(a.gateway)
	t.Cleanup(server.Close)
	a.gateway.SetURLs(server.URL, "")
	google := httptest.NewServer(fakegoogle.New(fakegoogle.Config{ClientID: "client", ClientSecret: "key", RedirectURL: "https://app.example.test/api/auth/google/callback"}))
	t.Cleanup(google.Close)
	a.app = register(t, a.engine, &config.Config{GoogleClientID: "client", GoogleClientSecret: "key", GoogleAuthURL: google.URL + "/authorize", GoogleTokenURL: google.URL + "/token",
		JWTSecret: testSecret, DataEncryptionKey: "data-key", MidtransServerKey: "sk", MidtransSignatureKey: "sig", MidtransBaseURL: server.URL,
		FrontendBaseURL: "https://app.example.test", AccessTokenTTL: time.Hour}, db, cache)

	a.owner, a.customer = testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	a.stranger, a.admin = testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "admin")
	db.Model(a.admin).Update("two_factor_at", time.Now()) // anything but development asks administrators for it
	a.provider = testutil.CreateProvider(t, db, a.owner.ID)
	a.service = testutil.CreateService(t, db, a.provider.ID, 60, 0)
	for day := range 7 {
		testutil.CreateSchedule(t, db, a.provider.ID, day, "09:00", "17:00")
	}
	return a
}

func (a *api) token(u *models.User) string {
	if u == nil {
		return ""
	}
	if a.tokens[u.ID] == "" {
		a.tokens[u.ID] = authtest.Token(a.t, a.db, testSecret, u)
	}
	return a.tokens[u.ID]
}

// call expects a status and returns the decoded body.
func (a *api) call(user *models.User, method, path string, payload any, status int) object {
	a.t.Helper()
	return a.finish(call(a.t, a.engine, method, path, a.token(user), payload), status)
}

func (a *api) finish(c capture, status int) object {
	a.t.Helper()
	json := strings.HasPrefix(c.header.Get("Content-Type"), "application/json")
	if c.status != status {
		a.t.Errorf("%s %s: status %d, want %d (%.300s)", c.req.Method, c.req.URL.Path, c.status, status, c.body)
	} else if err := a.spec.validate(c.req, c.status, c.header, c.body, !json); err != nil {
		a.t.Error(err)
	}
	if c.status < 400 {
		a.done[a.spec.operation(c.req)] = true
	}
	return decode(c.body)
}

// at walks a decoded body: at(body, "booking", "id").
func at(v any, path ...any) any {
	for _, p := range path {
		switch key := p.(type) {
		case string:
			m, _ := v.(object)
			v = m[key]
		case int:
			l, _ := v.([]any)
			if key >= len(l) {
				return nil
			}
			v = l[key]
		}
	}
	return v
}

func decode(body []byte) object {
	var out object
	_ = json.Unmarshal(body, &out)
	return out
}

func soon(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }

func pngImage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (a *api) upload(user *models.User, path string, data []byte, status int) object {
	a.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("photo", "photo.png")
	_, _ = part.Write(data)
	form.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+a.token(user))
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, req)
	return a.finish(capture{req: req, status: w.Code, header: w.Header(), body: w.Body.Bytes()}, status)
}

var tokenInLink = regexp.MustCompile(`token=([\w-]+)`)

func (a *api) mailed(kind string) string {
	a.t.Helper()
	var payload string
	if err := a.db.Model(&models.Notification{}).Where("type = ?", kind).Order("id DESC").Limit(1).Pluck("payload", &payload).Error; err != nil {
		a.t.Fatal(err)
	}
	m := tokenInLink.FindStringSubmatch(payload)
	if m == nil {
		a.t.Fatalf("no link in the %s message", kind)
	}
	return m[1]
}

// TestEveryOperation calls the whole API once with success and checks each
// answer against the OpenAPI document. A new operation has to be added here.
func TestEveryOperation(t *testing.T) {
	a := newAPI(t)
	get, post, put, del := http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete
	pid := a.provider.ID
	mine := "/api/providers/" + pid

	for _, path := range []string{"/health/live", "/health/ready", "/api/health/live", "/api/health/ready", "/api/openapi.yaml", "/api/categories", "/api/cities", "/api/site/robots.txt", "/api/site/sitemap.xml", "/api/site/preview?path=/"} {
		a.call(nil, get, path, nil, 200)
	}

	t.Log("accounts")
	const email, password = "new@example.test", "kucing terbang tinggi"
	reg := call(t, a.engine, post, "/api/auth/register", "", object{"email": email, "password": password, "name": "Nina", "locale": "en"})
	a.finish(reg, 200)
	bearer := at(decode(reg.body), "token").(string)
	a.finish(call(t, a.engine, post, "/api/auth/resend-verification", bearer, nil), 200)
	a.call(nil, post, "/api/auth/verify-email", object{"token": a.mailed(models.NotificationTypeEmailVerification)}, 200)
	a.call(nil, post, "/api/auth/forgot-password", object{"email": email}, 200)
	a.call(nil, post, "/api/auth/reset-password", object{"token": a.mailed(models.NotificationTypePasswordReset), "password": password + "x"}, 200)
	login := call(t, a.engine, post, "/api/auth/login", "", object{"email": email, "password": password + "x"})
	a.finish(login, 200)
	bearer = at(decode(login.body), "token").(string)
	refresh := httptest.NewRequest(post, "/api/auth/refresh", nil)
	refresh.Header.Set("Cookie", login.header.Get("Set-Cookie"))
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, refresh)
	a.finish(capture{req: refresh, status: w.Code, header: w.Header(), body: w.Body.Bytes()}, 200)
	a.finish(call(t, a.engine, put, "/api/me/password", bearer, object{"current_password": password + "x", "new_password": password}), 200)
	settings := object{"name": "Nina B", "phone": "0812 3456 7890", "locale": "id", "email_reminders": false, "email_review_requests": true}
	if got := decode(a.raw(call(t, a.engine, put, "/api/me", bearer, settings), 200)); at(got, "user", "phone") != "0812 3456 7890" || at(got, "user", "email_reminders") != false {
		t.Errorf("settings = %v", got)
	}
	a.finish(call(t, a.engine, get, "/api/me/export", bearer, nil), 200)
	feed := a.finish(call(t, a.engine, post, "/api/me/calendar-feeds/customer", bearer, nil), 201)["url"].(string)
	a.finish(call(t, a.engine, get, "/api/me/calendar-feeds", bearer, nil), 200)
	a.call(nil, get, strings.TrimPrefix(feed, "https://app.example.test"), nil, 200)
	a.finish(call(t, a.engine, del, "/api/me/calendar-feeds/customer", bearer, nil), 204)
	a.finish(call(t, a.engine, get, "/api/me/sessions", bearer, nil), 200)
	a.finish(call(t, a.engine, del, "/api/me/sessions", bearer, nil), 204)
	other := a.call(nil, post, "/api/auth/login", object{"email": email, "password": password}, 200)["token"].(string)
	for _, one := range a.finish(call(t, a.engine, get, "/api/me/sessions", other, nil), 200)["sessions"].([]any) {
		if one.(object)["current"] == true {
			a.finish(call(t, a.engine, del, "/api/me/sessions/"+one.(object)["id"].(string), bearer, nil), 204)
		}
	}
	secret := a.finish(call(t, a.engine, post, "/api/me/two-factor", bearer, object{"password": password}), 200)["secret"].(string)
	recovery := a.finish(call(t, a.engine, post, "/api/me/two-factor/confirm", bearer, object{"code": authtest.Code(t, secret, time.Now())}), 200)
	a.finish(call(t, a.engine, get, "/api/me/two-factor", bearer, nil), 200)
	a.call(nil, post, "/api/auth/login", object{"email": email, "password": password}, 401)
	recovery = a.finish(call(t, a.engine, post, "/api/me/two-factor/recovery-codes", bearer, object{"password": password, "code": at(recovery, "recovery_codes", 0)}), 200)
	a.finish(call(t, a.engine, del, "/api/me/two-factor", bearer, object{"password": password, "code": at(recovery, "recovery_codes", 0)}), 204)
	a.finish(call(t, a.engine, del, "/api/me", bearer, object{"password": password}), 200)
	a.call(nil, post, "/api/auth/logout", nil, 200)
	a.call(a.customer, get, "/api/me", nil, 200)

	t.Log("signing in with Google")
	a.call(nil, get, "/api/features", nil, 200)
	a.call(nil, post, "/api/client-errors", object{"message": "x is undefined", "stack": "at y", "page": "/search", "release": "1"}, 204)
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	a.db.Exec("UPDATE users SET password = ? WHERE id = ?", hash, a.customer.ID)
	a.call(a.customer, post, "/api/auth/google/link", object{"password": password}, 200)
	start := call(t, a.engine, post, "/api/auth/google/start", "", object{"next": "/bookings"})
	a.finish(start, 200)
	page, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).
		PostForm(at(decode(start.body), "url").(string), url.Values{"email": {"nina@gmail.com"}, "name": {"Nina"}})
	if err != nil {
		t.Fatal(err)
	}
	page.Body.Close()
	browse := func(method, path, cookie string, body string) capture {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Cookie", strings.SplitN(cookie, ";", 2)[0])
		w := httptest.NewRecorder()
		a.engine.ServeHTTP(w, req)
		return capture{req: req, status: w.Code, header: w.Header(), body: w.Body.Bytes()}
	}
	back := browse(get, strings.TrimPrefix(page.Header.Get("Location"), "https://app.example.test"), start.header.Get("Set-Cookie"), "")
	a.finish(back, 303)
	a.finish(browse(post, "/api/auth/google/complete", back.header.Get("Set-Cookie"), "{}"), 200)
	a.db.Exec("UPDATE users SET google_sub = 'x' WHERE id = ?", a.customer.ID)
	a.call(a.customer, del, "/api/me/google", object{"password": password}, 204)

	t.Log("becoming a provider")
	profile := object{"business_name": "Salon Anggrek", "category": "kecantikan", "description": "d", "address": "Jl. A", "city": "Makassar", "phone": "+62 811-0000-111"}
	applied := a.call(a.stranger, post, "/api/providers", profile, 201)
	newID, _ := at(applied, "provider", "id").(string)
	if at(applied, "provider", "status") != "pending" || at(applied, "provider", "timezone") != "Asia/Makassar" || at(applied, "provider", "slug") != "salon-anggrek" {
		t.Errorf("application = %v", applied)
	}
	a.call(nil, get, "/api/providers/salon-anggrek", nil, 404)
	a.call(a.admin, get, "/api/admin/providers?status=pending", nil, 200)
	a.call(a.admin, get, "/api/admin/providers/"+newID, nil, 200)
	a.call(a.admin, post, "/api/admin/providers/"+newID+"/decision", object{"decision": "reject", "reason": "Alamat kurang lengkap"}, 200)
	profile["address"] = "Jl. Anggrek No. 1"
	a.call(a.stranger, put, "/api/providers/"+newID, profile, 200)
	a.call(a.stranger, post, "/api/providers/"+newID+"/resubmit", nil, 200)
	a.call(a.admin, post, "/api/admin/providers/"+newID+"/decision", object{"decision": "approve"}, 200)
	if page := a.call(nil, get, "/api/providers/salon-anggrek", nil, 200); at(page, "provider", "address") != "Jl. Anggrek No. 1" {
		t.Errorf("page = %v", page)
	}
	a.call(a.stranger, get, "/api/providers/me", nil, 200)

	t.Log("managing a business")
	a.call(a.owner, put, mine+"/rules", object{"min_notice_minutes": 60, "max_advance_days": 90, "buffer_minutes": 0, "cancellation_cutoff_hours": 12, "allow_series": true}, 200)
	created := a.call(a.owner, post, mine+"/services", object{"name": "Creambath", "duration": 60, "price": 75000}, 201)
	paid := at(created, "service", "id").(string)
	extra := at(a.call(a.owner, post, mine+"/services", object{"name": "Coba", "duration": 30, "price": 0, "is_active": false}, 201), "service", "id").(string)
	a.call(a.owner, put, mine+"/services/"+extra, object{"name": "Coba 2", "duration": 30, "price": 1000}, 200)
	a.call(a.owner, get, mine+"/services", nil, 200)
	a.call(a.owner, del, mine+"/services/"+extra, nil, 200)
	person := at(a.call(a.owner, get, mine+"/staff", nil, 200), "staff", 0, "id").(string)
	a.call(a.owner, put, mine+"/staff/"+person, object{"name": "Sari", "service_ids": []string{paid}}, 200)
	helper := at(a.call(a.owner, post, mine+"/staff", object{"name": "Mega", "service_ids": []string{paid}}, 201), "staff", "id").(string)
	a.call(a.owner, put, mine+"/staff/"+person+"/hours", object{"hours": weekOf("09:00", "17:00")}, 200)
	a.call(a.owner, get, mine+"/staff/"+person+"/hours", nil, 200)
	closed := a.call(a.owner, post, mine+"/exceptions", object{"date": soon(20), "end_date": soon(21), "reason": "Libur"}, 201)
	a.call(a.owner, get, mine+"/exceptions", nil, 200)
	a.call(a.owner, del, mine+"/exceptions/"+at(closed, "exceptions", 0, "id").(string), nil, 200)
	photo := a.upload(a.owner, mine+"/photos", pngImage(t), 201)
	photoID := at(photo, "photo", "id").(string)
	a.call(a.owner, put, mine+"/photos", object{"ids": []string{photoID}}, 200)
	a.call(nil, get, at(photo, "photo", "small_url").(string), nil, 200)

	t.Log("finding it")
	found := a.call(nil, get, "/api/providers?q=provider&category=kecantikan&min_price=0&max_price=100000&sort=price", nil, 200)
	if at(found, "providers", 0, "id") != pid || at(found, "providers", 0, "price_from") != 0.0 || at(found, "providers", 0, "photo", "id") != photoID {
		t.Errorf("search = %v", found)
	}
	a.call(a.customer, put, "/api/favorites/"+pid, nil, 200)
	if fav := a.call(a.customer, get, "/api/favorites", nil, 200); at(fav, "providers", 0, "id") != pid {
		t.Errorf("favourites = %v", fav)
	}
	a.call(a.customer, get, "/api/favorites/"+pid, nil, 200)
	a.call(a.customer, del, "/api/favorites/"+pid, nil, 200)
	a.call(a.owner, del, mine+"/photos/"+photoID, nil, 200)
	a.call(nil, get, fmt.Sprintf("%s/availability?service_id=%s&date=%s", mine, paid, soon(3)), nil, 200)
	a.call(nil, get, mine+"/availability/days?service_id="+paid, nil, 200)
	a.call(nil, get, mine+"/availability/days?service_id="+paid, nil, 200)
	a.call(nil, get, mine+"/availability/days", nil, 400)
	visit, leave := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer leave()
	stream := httptest.NewRequest(get, mine+"/availability/stream", nil).WithContext(visit)
	news := httptest.NewRecorder()
	a.engine.ServeHTTP(news, stream)
	a.finish(capture{req: stream, status: news.Code, header: news.Header(), body: news.Body.Bytes()}, 200)

	t.Log("a paid booking")
	slot := object{"date": soon(3), "start_time": "09:00", "end_time": "10:00"}
	booking := a.call(a.customer, post, "/api/bookings", object{"provider_id": pid, "service_id": paid, "customer_name": "Ann", "phone": "0811111111", "notes": "n", "slot": slot}, 201)
	path := fmt.Sprintf("/api/bookings/%.0f", at(booking, "booking", "id"))
	order, _ := at(booking, "booking", "payment", "order_id").(string)
	a.call(a.customer, post, path+"/pay", nil, 200)
	if err := a.gateway.SetStatus(order, "settlement", "bank_transfer"); err != nil {
		t.Fatal(err)
	}
	a.call(nil, post, "/api/payments/webhook", a.gateway.Notification(order), 200)
	forged := decode(a.gateway.Notification(order))
	forged["signature_key"] = strings.Repeat("0", 128)
	a.call(nil, post, "/api/payments/webhook", forged, 401)
	a.call(a.customer, post, path+"/payment/refresh", nil, 200)
	a.call(a.customer, get, path, nil, 200)
	a.call(a.customer, get, "/api/bookings?scope=upcoming", nil, 200)
	a.call(a.customer, put, path, object{"slot": object{"date": soon(4), "start_time": "10:00", "end_time": "11:00"}}, 200)
	a.call(a.customer, post, path+"/cancel", object{"reason": "sakit"}, 200)
	queue := a.call(a.admin, get, "/api/admin/refunds?status=manual_required", nil, 200)
	refund := fmt.Sprintf("/api/admin/refunds/%.0f", at(queue, "refunds", 0, "id"))
	a.call(a.admin, post, refund+"/retry", nil, 200)
	a.call(a.admin, post, refund+"/settle", object{"reference": "x"}, 409)
	a.db.Exec("UPDATE refunds SET status = 'manual_required'")
	a.call(a.admin, post, refund+"/settle", object{"reference": "TRX-1"}, 200)
	a.db.Exec("UPDATE refunds SET status = 'manual_required', completed_at = NULL")
	a.call(a.admin, post, refund+"/dismiss", object{"note": "sudah ditransfer"}, 200)

	t.Log("running the day")
	manual := a.call(a.owner, post, mine+"/bookings", object{"service_id": paid, "date": soon(1), "start_time": "13:00", "customer_name": "=HYPERLINK(1)", "customer_phone": "08123456789"}, 201)
	manualPath := fmt.Sprintf("%s/bookings/%.0f", mine, at(manual, "booking", "id"))
	a.call(a.owner, put, manualPath, object{"date": soon(1), "start_time": "14:00"}, 200)
	a.call(a.owner, get, manualPath, nil, 200)
	if got := a.call(a.owner, put, manualPath+"/staff", object{"staff_id": helper}, 200); at(got, "booking", "staff_name") != "Mega" {
		t.Errorf("handed over = %v", got)
	}
	a.call(a.owner, del, mine+"/staff/"+helper, nil, 409)
	unused := at(a.call(a.owner, post, mine+"/staff", object{"name": "Tono", "service_ids": []string{}}, 201), "staff", "id").(string)
	a.call(a.owner, del, mine+"/staff/"+unused, nil, 200)
	a.call(a.owner, get, mine+"/bookings?from="+soon(0)+"&to="+soon(7)+"&q=hyper&status=confirmed", nil, 200)
	past := func() string {
		b := testutil.CreateBooking(t, a.db, a.customer.ID, pid, &a.service.ID, soon(-2), fmt.Sprintf("%02d:00", 9+len(a.done)%8), fmt.Sprintf("%02d:00", 10+len(a.done)%8), models.BookingStatusConfirmed)
		return fmt.Sprintf("/api/bookings/%d", b.ID)
	}
	visited := past()
	a.call(a.owner, post, visited+"/complete", nil, 200)
	a.call(a.owner, post, past()+"/no-show", nil, 200)
	a.call(a.owner, get, mine+"/customers?q=ann", nil, 200)
	a.call(a.owner, get, mine+"/analytics?from="+soon(-7)+"&to="+soon(7), nil, 200)
	a.call(a.owner, get, mine+"/export/earnings", nil, 200)
	csv := call(t, a.engine, get, mine+"/export/bookings?locale=en&from="+soon(0)+"&to="+soon(7), a.token(a.owner), nil)
	a.finish(csv, 200)
	if !strings.Contains(string(csv.body), ",'=HYPERLINK(1),") {
		t.Errorf("a formula survived the export: %s", csv.body)
	}

	t.Log("promo codes")
	code := a.call(a.owner, post, mine+"/promo-codes", object{"code": "HEMAT", "kind": "percent", "value": 10}, 201)
	a.call(a.owner, get, mine+"/promo-codes", nil, 200)
	a.call(a.owner, put, fmt.Sprintf("%s/promo-codes/%.0f", mine, at(code, "promo_code", "id")), object{"max_uses": 10}, 200)
	a.call(a.customer, post, "/api/promo-codes/check", object{"provider_id": pid, "service_id": paid, "code": "hemat"}, 200)
	code = a.call(a.admin, post, "/api/admin/promo-codes", object{"code": "TEMU", "kind": "fixed", "value": 5000, "max_uses": 100, "ends_on": soon(30)}, 201)
	a.call(a.admin, get, "/api/admin/promo-codes", nil, 200)
	a.call(a.admin, put, fmt.Sprintf("/api/admin/promo-codes/%.0f", at(code, "promo_code", "id")), object{"is_active": false, "max_uses": 100}, 200)

	t.Log("a series")
	weekly := object{"provider_id": pid, "service_id": paid, "slot": object{"date": soon(8), "start_time": "09:00", "end_time": "10:00"}, "every_weeks": 1, "count": 3}
	if seen := a.call(a.customer, post, "/api/bookings/series/preview", weekly, 200); at(seen, "occurrences", 2, "available") != true {
		t.Errorf("preview = %v", seen)
	}
	repeated := a.call(a.customer, post, "/api/bookings", object{"provider_id": pid, "service_id": paid, "customer_name": "Ann", "slot": weekly["slot"], "repeat": object{"every_weeks": 1, "dates": []string{soon(15), soon(22)}}}, 201)
	repeatedPath := fmt.Sprintf("/api/bookings/%.0f", at(repeated, "booking", "id"))
	a.call(a.customer, get, repeatedPath+"/series", nil, 200)
	a.call(a.customer, get, repeatedPath+"/slots?scope=following&date="+soon(15), nil, 200)
	a.call(a.customer, get, repeatedPath+"/days", nil, 200)
	a.call(a.owner, get, repeatedPath+"/days", nil, 404)
	a.call(a.customer, post, repeatedPath+"/cancel", object{"reason": "x", "scope": "following"}, 200)

	t.Log("waitlist")
	holiday := at(a.call(a.owner, post, mine+"/exceptions", object{"date": soon(6)}, 201), "exceptions", 0, "id").(string)
	wish := object{"provider_id": pid, "service_id": paid, "date": soon(6)}
	waiting := a.call(a.customer, post, "/api/waitlist", wish, 201)
	a.call(a.customer, del, fmt.Sprintf("/api/waitlist/%.0f", at(waiting, "entry", "id")), nil, 200)
	a.call(a.customer, post, "/api/waitlist", wish, 201)
	a.call(a.owner, get, mine+"/waitlist", nil, 200)
	a.call(a.owner, del, mine+"/exceptions/"+holiday, nil, 200)
	if err := a.app.bookings.OfferFreeTimes(context.Background()); err != nil {
		t.Fatal(err)
	}
	offered := at(a.call(a.customer, get, "/api/waitlist", nil, 200), "entries", 0, "booking_id")
	a.call(a.customer, post, fmt.Sprintf("/api/bookings/%.0f/claim", offered), nil, 200)

	t.Log("reviews")
	review := at(a.call(a.customer, post, visited+"/review", object{"rating": 4, "comment": "Bagus"}, 201), "review", "id").(string)
	a.call(a.owner, put, "/api/reviews/"+review+"/reply", object{"reply": "Terima kasih"}, 200)
	if list := a.call(nil, get, mine+"/reviews", nil, 200); at(list, "rating_avg") != 4.0 || at(list, "reviews", 0, "reply") != "Terima kasih" || at(list, "distribution", 3) != 1.0 {
		t.Errorf("reviews = %v", list)
	}
	a.call(a.admin, get, "/api/admin/reviews?rating=4", nil, 200)
	a.call(a.admin, post, "/api/admin/reviews/"+review+"/moderate", object{"hide": true, "reason": "spam"}, 200)
	a.call(a.owner, get, mine+"/own-reviews", nil, 200)

	t.Log("notifications")
	inbox := a.call(a.customer, get, "/api/notifications", nil, 200)
	if at(inbox, "unread").(float64) < 3 || !strings.HasPrefix(at(inbox, "notifications", 0, "link").(string), "/") {
		t.Errorf("inbox = %v", inbox)
	}
	if got := a.call(a.customer, post, "/api/notifications/read", object{}, 200); at(got, "unread") != 0.0 {
		t.Errorf("unread = %v", got)
	}

	t.Log("the books")
	a.db.Exec("UPDATE users SET password = ? WHERE id = ?", hash, a.owner.ID)
	a.call(a.owner, put, mine+"/payout-account", object{"bank_name": "BCA", "account_holder": "PT X", "account_number": "1234567890", "password": password}, 200)
	a.call(a.owner, get, mine+"/balance", nil, 200)
	a.call(a.owner, get, mine+"/ledger", nil, 200)
	var some models.Booking
	a.db.First(&some, "provider_id = ?", pid)
	for range 2 {
		a.db.Create(&models.LedgerEntry{ProviderID: pid, BookingID: &some.ID, Kind: models.LedgerPayment, Amount: 5000})
	}
	a.db.Exec("UPDATE bookings SET status = 'cancelled' WHERE id = ?", some.ID)
	a.call(a.admin, get, "/api/admin/balances", nil, 200)
	for _, step := range []string{"paid", "cancel"} {
		payout := a.call(a.admin, post, "/api/admin/payouts", object{"provider_id": pid, "amount": 5000}, 201)
		one := fmt.Sprintf("/api/admin/payouts/%.0f/", at(payout, "payout", "id"))
		a.call(a.admin, post, one+step, object{"note": "TRX-1"}, 200)
		if step == "paid" {
			a.call(a.admin, post, one+"returned", object{"note": "rekening tutup"}, 200)
		}
	}
	a.call(a.admin, get, "/api/admin/payouts", nil, 200)
	a.call(a.owner, get, mine+"/payouts", nil, 200)

	t.Log("administration")
	user := fmt.Sprintf("/api/admin/users/%d", a.stranger.ID)
	a.call(a.admin, get, "/api/admin/overview", nil, 200)
	a.call(a.admin, get, "/api/admin/users?q=example&role=user&status=active", nil, 200)
	a.call(a.admin, get, user, nil, 200)
	a.call(a.admin, put, user+"/role", object{"role": "user"}, 200)
	a.call(a.admin, post, user+"/suspend", object{"reason": "penipuan"}, 200)
	a.call(a.admin, post, user+"/restore", nil, 200)
	a.db.Exec("UPDATE users SET two_factor_at = NOW() WHERE two_factor_at IS NULL")
	a.call(a.admin, post, user+"/reset-two-factor", nil, 200)
	a.call(a.admin, get, "/api/admin/bookings?q=ann&from="+soon(-7), nil, 200)
	a.call(a.admin, get, "/api/admin/payments?q="+order, nil, 200)
	a.db.Exec("UPDATE notifications SET status = 'dead_letter' WHERE id = (SELECT MIN(id) FROM notifications)")
	dead := a.call(a.admin, get, "/api/admin/notifications?status=dead_letter", nil, 200)
	a.call(a.admin, post, fmt.Sprintf("/api/admin/notifications/%.0f/retry", at(dead, "notifications", 0, "id")), nil, 200)
	category := a.call(a.admin, post, "/api/admin/categories", object{"slug": "musik", "name_id": "Musik", "name_en": "Music", "is_active": true}, 201)
	a.call(a.admin, put, fmt.Sprintf("/api/admin/categories/%.0f", at(category, "category", "id")), object{"name_id": "Musik & seni", "name_en": "Music & art", "is_active": false}, 200)
	a.call(a.admin, get, "/api/admin/categories", nil, 200)
	a.call(a.admin, put, mine+"/services/"+paid, object{"name": "Creambath", "duration": 60, "price": 80000}, 200)
	log := a.call(a.admin, get, "/api/admin/audit?limit=100", nil, 200)
	actions := map[string]bool{}
	for _, entry := range at(log, "audit").([]any) {
		actions[at(entry, "action").(string)] = true
	}
	for _, want := range []string{"provider.reject", "provider.approve", "refund.retry", "refund.settle", "refund.dismiss", "review.hide", "user.role", "user.suspend", "user.restore",
		"notification.retry", "category.create", "category.update", "PUT /api/providers/:providerId/services/:serviceId"} {
		if !actions[want] {
			t.Errorf("%s is not in the audit log", want)
		}
	}

	for _, id := range sortedKeys(maps.Collect(maps.All(operationIDs(t)))) {
		if !a.done[id] {
			t.Errorf("operation %s was never exercised", id)
		}
	}
}

// raw is finish for callers that need the bytes.
func (a *api) raw(c capture, status int) []byte { a.t.Helper(); a.finish(c, status); return c.body }

func weekOf(start, end string) []object {
	var out []object
	for day := range 7 {
		out = append(out, object{"day_of_week": day, "start_time": start, "end_time": end})
	}
	return out
}

type documented struct {
	method, path string
	public       bool
}

func operationIDs(t *testing.T) map[string]documented {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapi.Spec, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]documented{}
	for path, item := range doc.Paths {
		for method, node := range item {
			if !specMethods[method] {
				continue
			}
			var op struct {
				ID       string       `yaml:"operationId"`
				Security *[]yaml.Node `yaml:"security"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			out[op.ID] = documented{strings.ToUpper(method), path, op.Security != nil && len(*op.Security) == 0}
		}
	}
	return out
}

// TestAccessRules walks every documented operation with the wrong caller:
// nobody, an ordinary user on administrator routes, and a stranger on somebody
// else's business or booking.
func TestAccessRules(t *testing.T) {
	a := newAPI(t)
	b := testutil.CreateBooking(t, a.db, a.customer.ID, a.provider.ID, &a.service.ID, soon(-2), "09:00", "10:00", models.BookingStatusConfirmed)
	review := &models.Review{BookingID: b.ID, ProviderID: a.provider.ID, UserID: a.customer.ID, Rating: 5}
	if err := a.db.Omit("Booking", "Provider", "User").Create(review).Error; err != nil {
		t.Fatal(err)
	}
	fill := strings.NewReplacer("{providerId}", a.provider.ID, "{bookingId}", fmt.Sprint(b.ID), "{reviewId}", review.ID, "{userId}", fmt.Sprint(a.owner.ID),
		"{serviceId}", a.service.ID, "{width}", "320", "{refundId}", "1", "{notificationId}", "1", "{categoryId}", "1", "{photoId}", review.ID, "{exceptionId}", review.ID)
	payload := object{"slot": object{"date": soon(3), "start_time": "09:00", "end_time": "10:00"}, "reason": "x", "reply": "x", "rating": 5}

	private := 0
	for id, op := range operationIDs(t) {
		if op.public {
			continue
		}
		private++
		path := fill.Replace(op.path)
		if c := call(t, a.engine, op.method, path, "", payload); c.status != 401 {
			t.Errorf("%s without signing in: %d", id, c.status)
		}
		var want []int
		switch {
		case strings.HasPrefix(op.path, "/api/admin/"):
			want = []int{403}
		case strings.HasPrefix(op.path, "/api/providers/{providerId}") || op.path == "/api/reviews/{reviewId}/reply":
			want = []int{403}
		case strings.HasPrefix(op.path, "/api/bookings/{bookingId}"):
			want = []int{404} // does not even reveal that the booking exists
		default:
			continue
		}
		if c := call(t, a.engine, op.method, path, a.token(a.stranger), payload); c.status != want[0] {
			t.Errorf("%s as a stranger: %d, want %d (%.200s)", id, c.status, want[0], c.body)
		}
	}
	if private < 60 {
		t.Errorf("only %d private operations found", private)
	}
	var stored models.Booking
	if err := a.db.First(&stored, b.ID).Error; err != nil || stored.Status != models.BookingStatusConfirmed {
		t.Errorf("the booking changed: %s %v", stored.Status, err)
	}
}

// TestPublicAnswersHoldNoPersonalData looks for account data in what anybody
// can read.
func TestPublicAnswersHoldNoPersonalData(t *testing.T) {
	a := newAPI(t)
	b := testutil.CreateBooking(t, a.db, a.customer.ID, a.provider.ID, &a.service.ID, soon(-2), "09:00", "10:00", models.BookingStatusCompleted)
	a.db.Model(a.customer).Updates(object{"name": "Rahmat Hidayat", "phone": "081299998888"})
	a.call(a.customer, http.MethodPost, fmt.Sprintf("/api/bookings/%d/review", b.ID), object{"rating": 5, "comment": "ok"}, 201)
	for _, path := range []string{"/api/providers", "/api/providers/" + a.provider.Slug, "/api/providers/" + a.provider.ID + "/reviews"} {
		body := string(call(t, a.engine, http.MethodGet, path, "", nil).body)
		for _, secret := range []string{a.owner.Email, a.owner.Name, a.customer.Email, "Hidayat", "081299998888"} {
			if strings.Contains(body, secret) {
				t.Errorf("GET %s contains %q", path, secret)
			}
		}
	}
}

func TestOnlyApprovedProvidersArePublic(t *testing.T) {
	a := newAPI(t)
	page := "/api/providers/" + a.provider.Slug
	slots := fmt.Sprintf("/api/providers/%s/availability?service_id=%s&date=%s", a.provider.ID, a.service.ID, soon(3))
	booking := object{"provider_id": a.provider.ID, "service_id": a.service.ID, "customer_name": "Ann", "slot": object{"date": soon(3), "start_time": "09:00", "end_time": "10:00"}}
	for status, visible := range map[string]bool{"pending": false, "rejected": false, "suspended": false, "approved": true} {
		a.db.Model(a.provider).Update("status", status)
		want, wantBooking, count := 404, 404, 0.0
		if visible {
			want, wantBooking, count = 200, 201, 1
		}
		a.call(nil, http.MethodGet, page, nil, want)
		a.call(nil, http.MethodGet, slots, nil, want)
		a.call(nil, http.MethodGet, "/api/providers/"+a.provider.ID+"/reviews", nil, want)
		a.call(a.owner, http.MethodGet, "/api/providers/"+a.provider.ID+"/own-reviews", nil, 200)
		a.call(a.customer, http.MethodPut, "/api/favorites/"+a.provider.ID, nil, want)
		a.call(a.customer, http.MethodGet, "/api/favorites/"+a.provider.ID, nil, 200)
		if got := a.call(nil, http.MethodGet, "/api/providers", nil, 200); at(got, "pagination", "total") != count {
			t.Errorf("%s: search finds %v", status, at(got, "pagination", "total"))
		}
		if visible {
			continue
		}
		a.call(a.customer, http.MethodPost, "/api/bookings", booking, wantBooking)
	}
	a.db.Model(a.provider).Update("is_active", false)
	a.call(nil, http.MethodGet, page, nil, 404)
	a.call(a.customer, http.MethodPost, "/api/bookings", booking, 404)
}

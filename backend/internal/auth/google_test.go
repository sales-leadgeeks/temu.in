package auth_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/fakegoogle"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

const redirect = "https://app.example.test/api/auth/google/callback"

type googleEnv struct {
	*env
	google *fakegoogle.Server
}

func newGoogleEnv(t *testing.T) *googleEnv {
	e := newEnv(t)
	google := fakegoogle.New(fakegoogle.Config{ClientID: "client", ClientSecret: "key", RedirectURL: redirect})
	server := httptest.NewServer(google)
	t.Cleanup(server.Close)
	e.svc = auth.NewService(e.db, notification.NewOutbox("https://app.example.test"), auth.Config{Secret: "test-secret",
		Google: &auth.GoogleConfig{ClientID: "client", ClientSecret: "key", RedirectURL: redirect, AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: server.URL + "/token"}}).WithClock(e.now)
	e.engine = newEngine(e)
	return &googleEnv{env: e, google: google}
}

// browser keeps cookies like a real one.
type browser struct {
	e      *googleEnv
	cookie string
	bearer string
}

func (b *browser) do(method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if b.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "temu_google", Value: b.cookie})
	}
	if b.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+b.bearer)
	}
	w := httptest.NewRecorder()
	b.e.engine.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		if c.Name == "temu_google" {
			if b.cookie = c.Value; !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/auth/google" {
				b.e.t.Errorf("cookie = %+v", c)
			}
		}
	}
	return w, decode(w)
}

// visit goes to Google as a person and back, and returns the page it ends on.
func (b *browser) visit(p fakegoogle.Person, start string) *url.URL {
	b.e.t.Helper()
	w, body := b.do("POST", "/api/auth/google/"+start, `{"next":"/bookings?x=1","password":"`+password+`"}`)
	address, err := url.Parse(asString(body["url"]))
	if w.Code != 200 || err != nil || address.Host != "accounts.google.com" {
		b.e.t.Fatalf("start = %d %v", w.Code, body)
	}
	q := address.Query()
	if q.Get("client_id") != "client" || q.Get("redirect_uri") != redirect || q.Get("scope") != "openid email profile" || q.Get("state") == "" || q.Get("nonce") == "" {
		b.e.t.Fatalf("asked Google for %v", q)
	}
	return b.back(b.e.google.Allow(q, p))
}

func (b *browser) back(address string) *url.URL {
	b.e.t.Helper()
	u, _ := url.Parse(address)
	w, _ := b.do("GET", u.RequestURI(), "")
	to, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || err != nil || to.IsAbs() {
		b.e.t.Fatalf("callback = %d to %q", w.Code, w.Header().Get("Location"))
	}
	return to
}

func asString(v any) string { s, _ := v.(string); return s }

func (e *googleEnv) open() *browser { return &browser{e: e} }

func person(sub, address string) fakegoogle.Person {
	return fakegoogle.Person{Sub: sub, Email: address, Name: "Budi", Verified: true}
}

func (e *googleEnv) account(address string) *models.User {
	e.t.Helper()
	var u models.User
	if err := e.db.First(&u, "email = ?", address).Error; err != nil {
		e.t.Fatal(err)
	}
	return &u
}

func TestGoogleMakesAnAccount(t *testing.T) {
	e := newGoogleEnv(t)
	b := e.open()
	if to := b.visit(person("g1", "Budi@Gmail.com"), "start"); to.Path != "/login/google" || to.Query().Get("next") != "/bookings?x=1" || to.Query().Has("error") {
		t.Fatalf("came back to %s", to)
	}
	w, body := b.do("POST", "/api/auth/google/complete", `{}`)
	user, _ := body["user"].(map[string]any)
	if w.Code != 200 || user["email"] != "budi@gmail.com" || user["is_verified"] != true || user["has_password"] != false || user["google_linked"] != true {
		t.Fatalf("signed in = %d %v", w.Code, body)
	}
	if e.get("/who", asString(body["token"])) != 200 || b.cookie != "" {
		t.Error("no session, or the ticket is still there")
	}
	// The next visit finds the account by its permanent ID, whatever the address.
	b.visit(person("g1", "new-address@gmail.com"), "start")
	if _, again := b.do("POST", "/api/auth/google/complete", `{}`); again["user"].(map[string]any)["id"] != user["id"] {
		t.Error("a second visit made another account")
	}
	// An address Google does not run is not taken as proven.
	b.visit(person("g2", "budi@example.test"), "start")
	if e.account("budi@example.test").IsVerified {
		t.Error("verified without proof")
	}
	if e.mailedToken(models.NotificationTypeEmailVerification) == "" {
		t.Error("no verification email")
	}
	if to := b.visit(fakegoogle.Person{Sub: "g3", Email: "x@gmail.com"}, "start"); to.Query().Get("error") != "google_unverified_email" {
		t.Errorf("an unverified address: %s", to)
	}
}

func TestGoogleAndExistingAccounts(t *testing.T) {
	e := newGoogleEnv(t)
	register := func(address string, verified bool) string {
		r := e.post("/register", map[string]string{"email": address, "password": password, "name": "A"}, nil, "")
		e.db.Model(&models.User{}).Where("email = ?", address).Update("is_verified", verified)
		return r.token()
	}
	// Google runs the mailbox: same person.
	mine := register("sari@gmail.com", true)
	b := e.open()
	b.visit(person("s1", "sari@gmail.com"), "start")
	if w, _ := b.do("POST", "/api/auth/google/complete", `{}`); w.Code != 200 || e.get("/who", mine) != 200 {
		t.Error("linking a verified account failed or signed it out")
	}
	if to := b.visit(person("s2", "sari@gmail.com"), "start"); to.Query().Get("error") != "google_other_account" {
		t.Errorf("a second Google account: %s", to)
	}
	// Somebody squatted on the address before its owner came.
	squatter := register("owner@gmail.com", false)
	b.visit(person("o1", "owner@gmail.com"), "start")
	b.do("POST", "/api/auth/google/complete", `{}`)
	if u := e.account("owner@gmail.com"); !u.IsVerified || u.Password != "" || e.get("/who", squatter) != 401 {
		t.Error("whoever registered the address first still has a way in")
	}
	// Any other address needs the password first.
	register("dewi@example.test", true)
	if to := b.visit(person("d1", "dewi@example.test"), "start"); to.Query().Get("error") != "google_use_password" {
		t.Errorf("an address Google does not run: %s", to)
	}
	register("tono@kantor.test", true)
	if to := b.visit(fakegoogle.Person{Sub: "t1", Email: "tono@kantor.test", Domain: "kantor.test", Verified: true}, "start"); to.Query().Has("error") {
		t.Errorf("an organisation's address: %s", to)
	}
}

func TestLinkingGoogle(t *testing.T) {
	e := newGoogleEnv(t)
	b := e.open()
	if w, _ := b.do("POST", "/api/auth/google/link", ""); w.Code != 401 {
		t.Fatalf("link without an account = %d", w.Code)
	}
	b.bearer = e.register().token()
	if w, body := b.do("POST", "/api/auth/google/link", `{"password":"wrong"}`); w.Code != 403 || body["code"] != "wrong_password" {
		t.Fatalf("link with a wrong password = %d %v", w.Code, body)
	}
	if w, body := b.do("POST", "/api/auth/google/link", `{"password":"`+password+`"}`); w.Code != 403 || body["code"] != "email_not_verified" {
		t.Fatalf("link before verifying = %d %v", w.Code, body)
	}
	e.db.Exec("UPDATE users SET is_verified = TRUE")
	if to := b.visit(person("g1", "other-name@example.test"), "link"); to.Path != "/account/security" || to.Query().Get("google") != "linked" || b.cookie != "" {
		t.Fatalf("came back to %s", to)
	}
	other := e.open()
	other.visit(person("g1", "other-name@example.test"), "start")
	if _, body := other.do("POST", "/api/auth/google/complete", `{}`); body["user"].(map[string]any)["email"] != email {
		t.Fatalf("signed in as %v", body)
	}
	// One Google account cannot belong to two accounts.
	other.bearer = e.post("/register", map[string]string{"email": "second@example.test", "password": password, "name": "B"}, nil, "").token()
	e.db.Exec("UPDATE users SET is_verified = TRUE")
	if to := other.visit(person("g1", "x@example.test"), "link"); to.Query().Get("error") != "google_taken" {
		t.Errorf("taken twice: %s", to)
	}
	ctx, id := t.Context(), e.userID()
	if err := e.svc.UnlinkGoogle(ctx, id, "wrong"); err != auth.ErrWrongPassword {
		t.Errorf("unlink with a wrong password: %v", err)
	}
	if err := e.svc.UnlinkGoogle(ctx, id, password); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.UnlinkGoogle(ctx, id, password); err != auth.ErrGoogleNotLinked {
		t.Errorf("unlink twice: %v", err)
	}
}

func TestGoogleDoesNotSkipOtherChecks(t *testing.T) {
	e := newGoogleEnv(t)
	b := e.open()
	b.visit(person("g1", "budi@gmail.com"), "start")
	b.do("POST", "/api/auth/google/complete", `{}`)
	u := e.account("budi@gmail.com")
	hash, _ := auth.HashPassword(password)
	e.db.Model(u).Update("password", hash)
	setup, err := e.svc.BeginTwoFactor(t.Context(), u.ID, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ConfirmTwoFactor(t.Context(), u.ID, "00000000-0000-0000-0000-000000000000", authtest.Code(t, setup.Secret, e.now())); err != nil {
		t.Fatal(err)
	}
	b.visit(person("g1", "budi@gmail.com"), "start")
	if w, body := b.do("POST", "/api/auth/google/complete", `{}`); w.Code != 401 || body["code"] != "two_factor_required" {
		t.Fatalf("without the second factor = %d %v", w.Code, body)
	}
	e.advance(time.Minute)
	if w, body := b.do("POST", "/api/auth/google/complete", `{"code":"`+authtest.Code(t, setup.Secret, e.now())+`"}`); w.Code != 200 {
		t.Fatalf("with it = %d %v", w.Code, body)
	}
	e.db.Model(u).Updates(map[string]any{"suspended_at": time.Now(), "two_factor_at": nil})
	b.visit(person("g1", "budi@gmail.com"), "start")
	if _, body := b.do("POST", "/api/auth/google/complete", `{}`); body["code"] != "account_suspended" {
		t.Errorf("suspended = %v", body)
	}
}

func TestGoogleAnswersAreChecked(t *testing.T) {
	e := newGoogleEnv(t)
	failed := func(what string, to *url.URL, code string) {
		t.Helper()
		if to.Query().Get("error") != code {
			t.Errorf("%s: %s, want %s", what, to, code)
		}
	}
	var users int64
	for what, change := range map[string]func(jwt.MapClaims){
		"another issuer":   func(c jwt.MapClaims) { c["iss"] = "https://evil.example" },
		"another audience": func(c jwt.MapClaims) { c["aud"] = "somebody else" },
		"expired":          func(c jwt.MapClaims) { c["exp"] = e.now().Add(-2 * time.Minute).Unix() },
		"without an end":   func(c jwt.MapClaims) { delete(c, "exp") },
		"replayed nonce":   func(c jwt.MapClaims) { c["nonce"] = "old" },
		"nobody":           func(c jwt.MapClaims) { delete(c, "sub") },
	} {
		e.google.Claims = change
		failed(what, e.open().visit(person("g1", "budi@gmail.com"), "start"), "google_failed")
	}
	e.google.Claims = nil

	b := e.open()
	start := func() url.Values {
		_, body := b.do("POST", "/api/auth/google/start", `{"next":"//evil.example"}`)
		u, _ := url.Parse(asString(body["url"]))
		return u.Query()
	}
	q := start()
	to := b.back(redirect + "?error=access_denied&state=" + q.Get("state"))
	failed("cancelled", to, "google_cancelled")
	if to.Query().Has("next") {
		t.Errorf("leads to another site: %s", to)
	}
	// A link somebody else prepared does not work in this browser.
	start()
	strange := e.open()
	_, body := strange.do("POST", "/api/auth/google/start", `{}`)
	u, _ := url.Parse(asString(body["url"]))
	failed("somebody else's code", b.back(e.google.Allow(u.Query(), person("evil", "evil@gmail.com"))), "google_failed")
	failed("no cookie", e.open().back(redirect+"?code=x&state=y"), "google_failed")
	q = start()
	failed("no code", b.back(redirect+"?state="+q.Get("state")), "google_failed")
	q = start()
	failed("an invented code", b.back(redirect+"?code=x&state="+q.Get("state")), "google_failed")
	q = start()
	address := e.google.Allow(q, person("g1", "budi@gmail.com"))
	e.advance(11 * time.Minute)
	failed("too slow", b.back(address), "google_failed")
	if e.db.Model(&models.User{}).Count(&users); users != 0 {
		t.Errorf("%d accounts from bad answers", users)
	}
	if w, body := b.do("POST", "/api/auth/google/complete", `{}`); w.Code != 400 || body["code"] != "google_failed" {
		t.Errorf("complete without a ticket = %d %v", w.Code, body)
	}
}

func TestGoogleIsOffWithoutConfiguration(t *testing.T) {
	e := &googleEnv{env: newEnv(t)}
	b := e.open()
	if w, body := b.do("POST", "/api/auth/google/start", `{}`); w.Code != 404 || body["code"] != "google_off" {
		t.Errorf("start = %d %v", w.Code, body)
	}
}

// A Google account that somebody else linked does not survive a new password.
func TestResetEndsForeignWaysIn(t *testing.T) {
	e := newGoogleEnv(t)
	owner := e.register()
	e.db.Exec("UPDATE users SET is_verified = TRUE")
	reset := func() {
		t.Helper()
		if err := e.svc.ForgotPassword(t.Context(), email); err != nil {
			t.Fatal(err)
		}
		if r := e.post("/reset-password", map[string]string{"token": e.mailedToken(models.NotificationTypePasswordReset), "password": password}, nil, ""); r.code != 200 {
			t.Fatal(r.body)
		}
	}
	thief := e.open()
	thief.bearer = owner.token()
	thief.visit(person("thief", "thief@gmail.com"), "link")
	// One visit is still open at Google when the owner resets the password.
	_, body := thief.do("POST", "/api/auth/google/link", `{"password":"`+password+`"}`)
	open, _ := url.Parse(asString(body["url"]))
	reset()
	if to := thief.back(e.google.Allow(open.Query(), person("thief", "thief@gmail.com"))); to.Query().Get("error") != "google_failed" {
		t.Errorf("a link started before the reset was finished: %s", to)
	}
	thief.visit(person("thief", "thief@gmail.com"), "start")
	if _, body := thief.do("POST", "/api/auth/google/complete", `{}`); body["user"].(map[string]any)["email"] == email {
		t.Error("the linked Google account still opens the account")
	}
	if u := e.account(email); u.GoogleSub != nil {
		t.Error("the link is still there")
	}

	// Somebody who came with Google keeps it when they create a password.
	b := e.open()
	b.visit(person("own", "own@gmail.com"), "start")
	if err := e.svc.ForgotPassword(t.Context(), "own@gmail.com"); err != nil {
		t.Fatal(err)
	}
	e.post("/reset-password", map[string]string{"token": e.mailedToken(models.NotificationTypePasswordReset), "password": password}, nil, "")
	if u := e.account("own@gmail.com"); u.GoogleSub == nil || u.Password == "" {
		t.Error("creating the first password removed Google")
	}
}

// Whoever registers an address first cannot keep its owner out.
func TestSquattedAddress(t *testing.T) {
	e := newGoogleEnv(t)
	r := e.post("/register", map[string]string{"email": "owner@gmail.com", "password": password, "name": "A"}, nil, "")
	id := e.account("owner@gmail.com").ID
	setup, err := e.svc.BeginTwoFactor(t.Context(), id, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ConfirmTwoFactor(t.Context(), id, e.sessionOf(r), authtest.Code(t, setup.Secret, e.now())); err != nil {
		t.Fatal(err)
	}
	e.db.Model(&models.User{}).Where("id = ?", id).Update("google_sub", "squatter")

	const next = "matahari terbit pagi"
	if err := e.svc.ForgotPassword(t.Context(), "owner@gmail.com"); err != nil {
		t.Fatal(err)
	}
	e.post("/reset-password", map[string]string{"token": e.mailedToken(models.NotificationTypePasswordReset), "password": next}, nil, "")
	if r := e.post("/login", map[string]string{"email": "owner@gmail.com", "password": next}, nil, ""); r.code != 200 {
		t.Errorf("the owner cannot sign in after a reset: %v", r.body)
	}
	if u := e.account("owner@gmail.com"); u.TwoFactorAt != nil || u.GoogleSub != nil {
		t.Error("the squatter's settings are still there")
	}
	// Or the owner comes with Google.
	e.db.Model(&models.User{}).Where("id = ?", id).Updates(map[string]any{"google_sub": "squatter", "is_verified": false, "two_factor_at": time.Now()})
	b := e.open()
	if to := b.visit(person("owner", "owner@gmail.com"), "start"); to.Query().Has("error") {
		t.Fatalf("the owner is refused: %s", to)
	}
	if u := e.account("owner@gmail.com"); u.GoogleSub == nil || *u.GoogleSub != "owner" || u.TwoFactorAt != nil {
		t.Error("the owner did not take the address over")
	}
}

// Checking a password takes a while. What changes meanwhile still counts.
func TestSignInDuringAChange(t *testing.T) {
	e := newEnv(t)
	e.register()
	var checked models.User
	if err := e.db.First(&checked, "email = ?", email).Error; err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]map[string]any{
		"a new password": {"password": "other"}, "a second factor": {"two_factor_at": time.Now()}, "a suspension": {"suspended_at": time.Now()},
	} {
		e.db.Model(&models.User{}).Where("id = ?", checked.ID).Updates(change)
		if _, err := e.svc.StartSession(t.Context(), &checked, auth.Device{}); err == nil {
			t.Errorf("%s in between was missed", what)
		}
		e.db.Model(&models.User{}).Where("id = ?", checked.ID).Updates(map[string]any{"password": checked.Password, "two_factor_at": nil, "suspended_at": nil})
	}
	if _, err := e.svc.StartSession(t.Context(), &checked, auth.Device{}); err != nil {
		t.Errorf("without a change: %v", err)
	}
}

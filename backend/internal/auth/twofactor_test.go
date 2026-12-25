package auth_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/secretbox"
)

func (e *env) userID() uint {
	var u models.User
	if err := e.db.First(&u, "email = ?", email).Error; err != nil {
		e.t.Fatal(err)
	}
	return u.ID
}

func (e *env) login(code string) response {
	return e.post("/login", map[string]string{"email": email, "password": password, "code": code}, nil, "")
}

// enrol switches the second factor on and returns the app's secret and the
// recovery codes. The code used for it is spent.
func (e *env) enrol(sessionID string) (string, []string) {
	e.t.Helper()
	ctx, id := context.Background(), e.userID()
	setup, err := e.svc.BeginTwoFactor(ctx, id, password)
	if err != nil {
		e.t.Fatal(err)
	}
	codes, err := e.svc.ConfirmTwoFactor(ctx, id, sessionID, authtest.Code(e.t, setup.Secret, e.now()))
	if err != nil {
		e.t.Fatal(err)
	}
	return setup.Secret, codes
}

func (e *env) sessionOf(r response) string {
	claims, err := e.svc.Authenticate(context.Background(), r.token())
	if err != nil {
		e.t.Fatal(err)
	}
	return claims.SessionID
}

func TestTwoFactorSignIn(t *testing.T) {
	e := newEnv(t)
	here := e.register()
	elsewhere := e.login("")
	secret, recovery := e.enrol(e.sessionOf(here))
	if len(recovery) != 10 || len(slices.Compact(slices.Sorted(slices.Values(recovery)))) != 10 {
		t.Fatalf("recovery codes = %v", recovery)
	}
	if e.get("/who", here.token()) != 200 || e.get("/who", elsewhere.token()) != 401 {
		t.Error("only the device that showed a code stays signed in")
	}

	if r := e.login(""); r.code != 401 || r.body["code"] != "two_factor_required" || r.cookie != nil {
		t.Fatalf("password only = %d %v", r.code, r.body)
	}
	if r := e.post("/login", map[string]string{"email": email, "password": "not the password", "code": authtest.Code(t, secret, e.now())}, nil, ""); r.body["code"] != "bad_credentials" {
		t.Fatalf("wrong password with a code = %v", r.body)
	}
	if r := e.login(authtest.Code(t, secret, e.now())); r.body["code"] != "two_factor_invalid" {
		t.Fatalf("the code used for the setup works again: %v", r.body)
	}
	e.advance(30 * time.Second)
	code := authtest.Code(t, secret, e.now())
	if r := e.login(code[:3] + " " + code[3:]); r.code != 200 || r.token() == "" || r.body["user"].(map[string]any)["two_factor"] != true {
		t.Fatalf("with a code = %d %v", r.code, r.body)
	}

	// Each recovery code works once, however it is typed.
	if r := e.login(strings.ToLower(strings.ReplaceAll(recovery[0], "-", " "))); r.code != 200 {
		t.Fatalf("recovery code = %d %v", r.code, r.body)
	}
	if r := e.login(recovery[0]); r.body["code"] != "two_factor_invalid" {
		t.Fatalf("a recovery code works twice: %v", r.body)
	}
	if left, _ := e.svc.RecoveryCodesLeft(context.Background(), e.userID()); left != 9 {
		t.Errorf("%d codes left", left)
	}
	var told []string
	e.db.Model(&models.Notification{}).Where("type = ?", models.NotificationTypeSecurityChanged).Order("id").Pluck("payload->>'what'", &told)
	if !slices.Equal(told, []string{models.SecurityTwoFactorOn, models.SecurityRecoveryCodeUsed}) {
		t.Errorf("told the owner about %v", told)
	}

	// On a proven address a new password does not get around the second factor.
	e.db.Exec("UPDATE users SET is_verified = TRUE")
	if r := e.post("/forgot-password", map[string]string{"email": email}, nil, ""); r.code != 200 {
		t.Fatal(r.body)
	}
	const next = "matahari terbit pagi"
	if r := e.post("/reset-password", map[string]string{"token": e.mailedToken(models.NotificationTypePasswordReset), "password": next}, nil, ""); r.code != 200 {
		t.Fatal(r.body)
	}
	if r := e.post("/login", map[string]string{"email": email, "password": next}, nil, ""); r.body["code"] != "two_factor_required" {
		t.Errorf("after a reset = %v", r.body)
	}
}

func TestCodesCannotBeGuessed(t *testing.T) {
	e := newEnv(t)
	secret, _ := e.enrol(e.sessionOf(e.register()))
	e.advance(time.Minute)
	limited := 0
	for range 15 {
		// Strangers who do not know the password do not use up the owner's tries.
		e.post("/login", map[string]string{"email": email, "password": "wrong password", "code": "000000"}, nil, "")
	}
	for range 12 {
		_, err := e.svc.Login(context.Background(), auth.Credentials{Email: email, Password: password, Code: "000000", MayTryCode: func(uint) bool { limited++; return limited <= 10 }}, auth.Device{})
		if limited <= 10 && !errors.Is(err, auth.ErrTwoFactorInvalid) || limited > 10 && !errors.Is(err, auth.ErrTooManyCodes) {
			t.Fatalf("try %d: %v", limited, err)
		}
	}
	// Two requests with the same right code: one wins.
	var wins atomic.Int32
	var wg sync.WaitGroup
	code := authtest.Code(t, secret, e.now())
	for range 8 {
		wg.Go(func() {
			if _, err := e.svc.Login(context.Background(), auth.Credentials{Email: email, Password: password, Code: code}, auth.Device{}); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("one code signed in %d times", wins.Load())
	}
}

func TestTwoFactorChangesNeedPasswordAndCode(t *testing.T) {
	e := newEnv(t)
	ctx, session := context.Background(), e.sessionOf(e.register())
	id := e.userID()
	want := func(what string, err, target error) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Errorf("%s: %v, want %v", what, err, target)
		}
	}
	_, err := e.svc.BeginTwoFactor(ctx, id, "wrong")
	want("start with a wrong password", err, auth.ErrWrongPassword)
	_, err = e.svc.ConfirmTwoFactor(ctx, id, session, "123456")
	want("confirm without a start", err, auth.ErrTwoFactorNoSetup)
	want("switch off what is off", e.svc.DisableTwoFactor(ctx, id, password, "123456"), auth.ErrTwoFactorOff)
	if _, err := e.svc.BeginTwoFactor(ctx, id, password); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.ConfirmTwoFactor(ctx, id, session, "12")
	want("confirm with a wrong code", err, auth.ErrTwoFactorInvalid)
	if r := e.login(""); r.code != 200 {
		t.Errorf("an unfinished setup locks the owner out: %v", r.body)
	}

	secret, old := e.enrol(session)
	_, err = e.svc.BeginTwoFactor(ctx, id, password)
	want("start twice", err, auth.ErrTwoFactorOn)
	want("switch off with a wrong code", e.svc.DisableTwoFactor(ctx, id, password, "000000"), auth.ErrTwoFactorInvalid)
	want("switch off with a wrong password", e.svc.DisableTwoFactor(ctx, id, "wrong", old[1]), auth.ErrWrongPassword)
	e.advance(time.Minute)
	fresh, err := e.svc.RenewRecoveryCodes(ctx, id, password, authtest.Code(t, secret, e.now()))
	if err != nil || slices.Contains(fresh, old[0]) {
		t.Fatalf("renewed = %v %v", fresh, err)
	}
	want("an old recovery code", e.svc.DisableTwoFactor(ctx, id, password, old[0]), auth.ErrTwoFactorInvalid)
	if err := e.svc.DisableTwoFactor(ctx, id, password, fresh[0]); err != nil {
		t.Fatal(err)
	}
	if r := e.login(""); r.code != 200 {
		t.Errorf("after switching it off: %v", r.body)
	}
	var rows int64
	e.db.Raw("SELECT (SELECT COUNT(*) FROM two_factor_secrets) + (SELECT COUNT(*) FROM recovery_codes)").Scan(&rows)
	if rows != 0 {
		t.Errorf("%d secrets left behind", rows)
	}
	e.db.Model(&models.User{}).Where("id = ?", id).Update("password", "")
	_, err = e.svc.BeginTwoFactor(ctx, id, "")
	want("an account without a password", err, auth.ErrNoPassword)
}

// Codes keep working while the encryption key is changed.
func TestTwoFactorAfterANewKey(t *testing.T) {
	e := newEnv(t)
	service := func(keys ...string) *auth.Service {
		box, err := secretbox.New(keys[0], keys[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		return auth.NewService(e.db, notification.NewOutbox(""), auth.Config{Secret: "test-secret", Box: box}).WithClock(e.now)
	}
	session := e.sessionOf(e.register())
	e.svc = service("first")
	secret, _ := e.enrol(session)
	try := func(s *auth.Service) error {
		e.advance(time.Minute)
		_, err := s.Login(context.Background(), auth.Credentials{Email: email, Password: password, Code: authtest.Code(t, secret, e.now())}, auth.Device{})
		return err
	}
	if err := try(service("second", "first")); err != nil {
		t.Fatalf("during the change: %v", err)
	}
	if err := try(service("second")); err != nil {
		t.Errorf("a used secret was not written with the new key: %v", err)
	}
	if err := try(service("third")); !errors.Is(err, secretbox.ErrUnreadable) {
		t.Errorf("with a lost key: %v", err)
	}
}

func TestAdministratorsNeedASecondFactor(t *testing.T) {
	e := newEnv(t)
	r := e.register()
	e.db.Model(&models.User{}).Where("id = ?", e.userID()).Update("role", models.RoleAdmin)
	if code := e.get("/admin", r.token()); code != 200 {
		t.Fatalf("where it is not required: %d", code)
	}
	strict := auth.NewService(e.db, notification.NewOutbox(""), auth.Config{Secret: "test-secret", AdminTwoFactor: true}).WithClock(e.now)
	claims, err := strict.Authenticate(context.Background(), r.token())
	if err != nil || claims.Role != models.RoleUser || !claims.NeedsTwoFactor {
		t.Fatalf("without a second factor: %+v %v", claims, err)
	}
	e.svc = strict
	e.enrol(claims.SessionID)
	if claims, err = strict.Authenticate(context.Background(), r.token()); err != nil || claims.Role != models.RoleAdmin || claims.NeedsTwoFactor {
		t.Errorf("with a second factor: %+v %v", claims, err)
	}
}

func TestSessionList(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	here, phone, laptop := e.register(), e.login(""), e.login("")
	id := e.userID()
	found, err := e.svc.Sessions(ctx, id)
	if err != nil || len(found) != 3 {
		t.Fatalf("sessions = %v %v", found, err)
	}
	if err := e.svc.EndSession(ctx, id+1, e.sessionOf(phone)); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Errorf("somebody else ends it: %v", err)
	}
	if err := e.svc.EndSession(ctx, id, e.sessionOf(phone)); err != nil {
		t.Fatal(err)
	}
	if e.get("/who", phone.token()) != 401 || e.post("/refresh", nil, phone.cookie, "").code != 401 || e.get("/who", laptop.token()) != 200 {
		t.Error("the wrong device was signed out")
	}
	if err := e.svc.EndOtherSessions(ctx, id, e.sessionOf(here)); err != nil {
		t.Fatal(err)
	}
	if e.get("/who", laptop.token()) != 401 || e.get("/who", here.token()) != 200 {
		t.Error("others stay, or this device was signed out")
	}
	if found, _ := e.svc.Sessions(ctx, id); len(found) != 1 {
		t.Errorf("%d devices left", len(found))
	}
}

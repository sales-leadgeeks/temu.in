package account_test

import (
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/account"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/testutil"
)

type object = map[string]any

func TestAccountEndpoints(t *testing.T) {
	e := newEnv(t)
	engine := gin.New()
	account.NewHandlers(e.service, ratelimit.New(nil)).Register(engine.Group("/api", authtest.Stub()))
	u := e.user(t, "Rahmat")

	code, body := authtest.Call(t, engine, u, "GET", "/me", nil)
	if me, _ := body["user"].(object); code != 200 || me["name"] != "Rahmat" || me["has_provider"] != false || me["password"] != nil {
		t.Errorf("me = %d %v", code, body)
	}
	testutil.CreateProvider(t, e.db, u.ID)
	settings := object{"name": " Rahmat H ", "phone": "0812 1111 2222", "locale": "en", "email_reminders": false, "email_review_requests": false}
	code, body = authtest.Call(t, engine, u, "PUT", "/me", settings)
	if me, _ := body["user"].(object); code != 200 || me["name"] != "Rahmat H" || me["locale"] != "en" || me["email_reminders"] != false || me["has_provider"] != true {
		t.Errorf("update = %d %v", code, body)
	}
	for name, bad := range map[string]object{"empty name": {"name": " "}, "language": {"locale": "fr"}, "phone": {"phone": "call me"}} {
		in := object{}
		for _, part := range []object{settings, bad} {
			for k, v := range part {
				in[k] = v
			}
		}
		if code, _ := authtest.Call(t, engine, u, "PUT", "/me", in); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if code, body := authtest.Call(t, engine, u, "GET", "/me/export", nil); code != 200 || body["account"] == nil {
		t.Errorf("export = %d %v", code, body)
	}

	if code, _ := authtest.Call(t, engine, u, "PUT", "/me/password", object{"current_password": password, "new_password": "kereta malam ke Solo"}); code != 200 {
		t.Errorf("change password = %d", code)
	}
	// Guessing the password of an unlocked phone ends after a few attempts,
	// with either of the forms that ask for it.
	for i := range 9 {
		if code, _ := authtest.Call(t, engine, u, "DELETE", "/me", object{"password": "tebakan"}); code != 403 && code != 401 && code != 400 {
			t.Errorf("guess %d = %d", i, code)
		}
	}
	if code, _ := authtest.Call(t, engine, u, "DELETE", "/me", object{"password": "kereta malam ke Solo"}); code != 429 {
		t.Errorf("after ten attempts = %d, want 429", code)
	}
	other := e.user(t, "Wati")
	if code, body := authtest.Call(t, engine, other, "DELETE", "/me", object{"password": password}); code != 200 {
		t.Errorf("delete = %d %v", code, body)
	}
	for _, path := range []string{"/me", "/me/export"} {
		if code, _ := authtest.Call(t, engine, nil, "GET", path, nil); code != 401 {
			t.Errorf("anonymous %s = %d", path, code)
		}
	}
}

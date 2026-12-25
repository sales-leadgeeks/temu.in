package account_test

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/account"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/ratelimit"
)

func TestSecurityEndpoints(t *testing.T) {
	e := newEnv(t)
	engine := gin.New()
	account.NewHandlers(e.service, ratelimit.New(nil)).Register(engine.Group("/api", authtest.Stub()))
	u := e.user(t, "Budi")
	other, _ := e.accounts.StartSession(ctx, u, auth.Device{IP: "10.0.0.1", UserAgent: "Firefox"})
	call := func(method, path string, payload any, want int, code any) map[string]any {
		t.Helper()
		status, body := authtest.Call(t, engine, u, method, path, payload)
		if status != want || (code != nil && body["code"] != code) {
			t.Errorf("%s %s = %d %v, want %d %v", method, path, status, body, want, code)
		}
		return body
	}
	type object = map[string]any
	list := call("GET", "/me/sessions", nil, 200, nil)["sessions"].([]any)
	if len(list) != 1 || list[0].(object)["ip"] != "10.0.0.1" || list[0].(object)["current"] != false {
		t.Fatalf("sessions = %v", list)
	}
	call("DELETE", "/me/sessions/x", nil, 404, "session_not_found")
	call("DELETE", "/me/sessions/"+list[0].(object)["id"].(string), nil, 204, nil)
	if _, err := e.accounts.Authenticate(ctx, other.Access); err == nil {
		t.Error("the device is still signed in")
	}
	call("DELETE", "/me/sessions", nil, 204, nil)

	call("POST", "/me/two-factor", object{"password": "salah"}, 403, "wrong_password")
	call("DELETE", "/me/two-factor", object{"password": password, "code": "123456"}, 409, "two_factor_off")
	secret := call("POST", "/me/two-factor", object{"password": password}, 200, nil)["secret"].(string)
	call("POST", "/me/two-factor/confirm", object{"code": "x"}, 403, "two_factor_invalid")
	codes := call("POST", "/me/two-factor/confirm", object{"code": authtest.Code(t, secret, time.Now())}, 200, nil)["recovery_codes"].([]any)
	if state := call("GET", "/me/two-factor", nil, 200, nil); state["enabled"] != true || state["recovery_codes_left"] != 10.0 {
		t.Errorf("state = %v", state)
	}
	codes = call("POST", "/me/two-factor/recovery-codes", object{"password": password, "code": codes[0]}, 200, nil)["recovery_codes"].([]any)
	call("DELETE", "/me/two-factor", object{"password": password, "code": codes[3]}, 204, nil)
	for range 12 {
		if status, _ := authtest.Call(t, engine, u, "POST", "/me/two-factor", object{"password": "salah"}); status == 429 {
			return
		}
	}
	t.Error("the password can be guessed without limit")
}

package validator

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type form struct {
	Name  string `json:"name" binding:"required,not_empty,max=5"`
	Email string `json:"email" binding:"omitempty,email"`
	Phone string `json:"phone" binding:"omitempty,phone"`
	Count int    `json:"count" binding:"omitempty,min=2,oneof=2 4"`
}

func bind(body string) (ok bool, code string, fields []string) {
	res := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(res)
	c.Request = httptest.NewRequest("POST", "/", strings.NewReader(body))
	ok = BindAndValidate(c, &form{})
	var out struct {
		Code    string            `json:"code"`
		Details []ValidationError `json:"details"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	for _, d := range out.Details {
		fields = append(fields, d.Field+": "+d.Message)
	}
	return ok, out.Code, fields
}

func TestBindAndValidate(t *testing.T) {
	for _, good := range []string{`{"name":"Budi"}`, `{"name":"Budi","email":"a@example.test","phone":"+62 812-3456.789","count":4}`} {
		if ok, code, _ := bind(good); !ok {
			t.Errorf("%s was refused: %s", good, code)
		}
	}
	for body, want := range map[string]string{
		`{}`:                          "name: This field is required",
		`{"name":"  "}`:               "name: This field cannot be empty",
		`{"name":"Budiman"}`:          "name: Value is too long",
		`{"name":"B","email":"x"}`:    "email: Invalid email format",
		`{"name":"B","phone":"call"}`: "phone: Invalid phone number",
		`{"name":"B","count":1}`:      "count: Value is too short",
		`{"name":"B","count":3}`:      "count: Invalid value",
	} {
		if ok, code, fields := bind(body); ok || code != "validation_failed" || len(fields) != 1 || fields[0] != want {
			t.Errorf("%s: %v %s %v, want %q", body, ok, code, fields, want)
		}
	}
	// Nothing about the decoder or our types reaches the client.
	for _, body := range []string{``, `{`, `[]`, `{"name":1}`, "{\"name\":\"\xff\"}", `{"name":"a\u0000"}`} {
		if ok, code, fields := bind(body); ok || code != "invalid_json" || fields != nil {
			t.Errorf("%q: %v %s %v", body, ok, code, fields)
		}
	}
}

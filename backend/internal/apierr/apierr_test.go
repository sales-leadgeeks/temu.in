package apierr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func respond(err error) (int, string) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/x", nil)
	Respond(c, err)
	return w.Code, w.Body.String()
}

func TestRespond(t *testing.T) {
	taken := New(409, "slot_taken", "slot is taken")
	if code, body := respond(fmt.Errorf("create: %w", taken)); code != 409 || body != `{"code":"slot_taken","error":"slot is taken"}` {
		t.Errorf("wrapped error: %d %s", code, body)
	}
	detailed := taken.WithDetails(map[string]int{"n": 1})
	if code, body := respond(detailed); code != 409 || !strings.Contains(body, `"details":{"n":1}`) {
		t.Errorf("details: %d %s", code, body)
	}
	if !errors.Is(detailed, taken) || taken.Details != nil {
		t.Error("WithDetails must return a matching copy and leave the original alone")
	}
	code, body := respond(errors.New(`pq: relation "secret_table" does not exist`))
	if code != 500 || strings.Contains(body, "secret_table") || !strings.Contains(body, `"code":"internal"`) {
		t.Errorf("internal error leaked: %d %s", code, body)
	}
}

func TestVisitorLeft(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs strings.Builder
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(before)
	ctx, leave := context.WithCancel(t.Context())
	answer := func(err error) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/x", nil).WithContext(ctx)
		Respond(c, err)
		return c.Writer.Status()
	}
	cancelled := fmt.Errorf("count providers: %w", context.Canceled)
	if code := answer(cancelled); code != 500 || logs.Len() == 0 {
		t.Errorf("something else was cancelled: %d %q", code, logs.String())
	}
	logs.Reset()
	leave()
	if code := answer(cancelled); code != StatusClientClosedRequest || logs.Len() != 0 {
		t.Errorf("the visitor left: %d %q", code, logs.String())
	}
}

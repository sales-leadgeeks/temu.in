package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

// StartSentry sends errors to Sentry. The returned function sends what is left.
func StartSentry(dsn, environment, release string) (func(), error) {
	if err := sentry.Init(sentry.ClientOptions{Dsn: dsn, Environment: environment, Release: release, ServerName: "api", MaxBreadcrumbs: -1}); err != nil {
		return nil, fmt.Errorf("start Sentry: %w", err)
	}
	return Flush, nil
}

// Flush sends the reports that are still waiting.
func Flush() { sentry.Flush(3 * time.Second) }

// SentryHandler reports everything that is logged as an error, and passes all
// records on. Errors are logged without personal data already; what looks like
// it is removed all the same.
type SentryHandler struct{ slog.Handler }

func (h SentryHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError && r.Message != "http request" { // the cause has a record of its own
		event := sentry.NewEvent()
		event.Level, event.Logger, event.Message, event.Timestamp = sentry.LevelError, "api", r.Message, r.Time
		// One issue per message, whatever the details.
		event.Fingerprint = []string{r.Message}
		details := sentry.Context{}
		r.Attrs(func(a slog.Attr) bool {
			value := Scrub(a.Value.String())
			details[a.Key] = value
			if a.Key == "error" {
				event.Message += ": " + value
			}
			return true
		})
		event.Contexts = map[string]sentry.Context{"log": details}
		sentry.CaptureEvent(event)
	}
	return h.Handler.Handle(ctx, r)
}

func (h SentryHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return SentryHandler{h.Handler.WithAttrs(attrs)}
}

func (h SentryHandler) WithGroup(name string) slog.Handler {
	return SentryHandler{h.Handler.WithGroup(name)}
}

var secrets = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`), "[email]"},
	{regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+`), "[token]"},
	{regexp.MustCompile(`(?i)((?:token|code|state|password|secret|key)=)[^&\s"']+`), "${1}[removed]"},
	{regexp.MustCompile(`/api/calendar/[^\s"')]+`), "/api/calendar/[removed]"},
	{regexp.MustCompile(`(?:\+?62|0)8\d{7,12}\b`), "[phone]"},
}

// Scrub removes what looks like an address, a phone number or a secret.
func Scrub(text string) string {
	for _, s := range secrets {
		text = s.pattern.ReplaceAllString(text, s.replacement)
	}
	return text
}

var limitReports = ratelimit.Rule{Name: "client-errors", Limit: 20, Window: 10 * time.Minute}

type clientError struct {
	Message string `json:"message" binding:"required,max=2000"`
	Stack   string `json:"stack" binding:"max=8000"`
	// Page is a path without its query.
	Page    string `json:"page" binding:"max=300"`
	Release string `json:"release" binding:"max=100"`
}

// ClientErrors takes reports of errors in the web app. They go into the log, and
// from there to Sentry, so the page needs no script and no connection to another
// company.
func ClientErrors(limits *ratelimit.Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in clientError
		if !validator.BindAndValidate(c, &in) || !limits.Check(c, limitReports, ratelimit.Client(c)) {
			return
		}
		page, _, _ := strings.Cut(in.Page, "?")
		slog.ErrorContext(c.Request.Context(), "error in the web app", "error", Scrub(in.Message), "stack", Scrub(in.Stack), "page", Scrub(page), "release", in.Release)
		c.Status(http.StatusNoContent)
	}
}

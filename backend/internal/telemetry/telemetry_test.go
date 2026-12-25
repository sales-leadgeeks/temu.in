package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gorm.io/gorm"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 {
		t.Fatalf("metrics = %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestMetrics(t *testing.T) {
	db := testutil.DB(t)
	owner, customer := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	testutil.CreateBooking(t, db, customer.ID, p.ID, nil, time.Now().AddDate(0, 0, 3).Format("2006-01-02"), "09:00", "10:00", models.BookingStatusConfirmed)
	if err := db.Create(&models.Notification{Type: "x", Channel: "email", DeduplicationKey: "a", RecipientEmail: customer.Email, Status: models.NotificationStatusDeadLetter, Payload: "{}", NextAttemptAt: new(time.Now())}).Error; err != nil {
		t.Fatal(err)
	}
	m := NewMetrics()
	m.Watch(db, nil)

	engine := gin.New()
	engine.Use(m.Middleware())
	engine.GET("/bookings/:id", func(c *gin.Context) { c.Status(204) })
	for _, path := range []string{"/bookings/7", "/bookings/8", "/api/calendar/secret.ics"} {
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	m.Expect("refunds") // and it never succeeds
	m.Job("reminders", time.Second, nil)
	m.Job("reminders", time.Second, errors.New("x"))
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer other.Close()
	if res, err := m.Client("midtrans", time.Second).Get(other.URL + "/order-77"); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}

	out := scrape(t, m)
	for _, want := range []string{
		`temu_http_request_duration_seconds_count{method="GET",route="/bookings/:id",status="204"} 2`,
		`temu_http_request_duration_seconds_count{method="GET",route="none",status="404"} 1`,
		`temu_job_duration_seconds_count{name="reminders",result="error"} 1`,
		`temu_job_last_success_timestamp_seconds{name="reminders"}`, `temu_job_last_success_timestamp_seconds{name="refunds"}`,
		`temu_outgoing_request_duration_seconds_count{result="5xx",service="midtrans"} 1`,
		`temu_bookings_last_day{status="confirmed"} 1`,
		`temu_outbox_messages{channel="email",status="dead_letter"} 1`,
		`temu_business_metrics_up 1`,
		`go_sql_open_connections`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "order-77") || strings.Contains(out, customer.Email) {
		t.Error("the metrics contain an address")
	}
}

// A database that does not answer hides its own numbers, not the others.
func TestMetricsWithoutADatabase(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &business{db: testutil.DB(t)}
	b.context = ctx
	m := NewMetrics()
	m.registry.MustRegister(b)
	if out := scrape(t, m); !strings.Contains(out, "temu_business_metrics_up 0") || !strings.Contains(out, "go_goroutines") {
		t.Errorf("metrics = %s", out)
	}
}

func TestTraces(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(trace.NewTracerProvider(trace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(trace.NewTracerProvider()) })
	db := testutil.DB(t).Session(&gorm.Session{NewDB: true})
	if err := TraceQueries(db); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	engine.Use(Trace())
	engine.GET("/users/:id", func(c *gin.Context) {
		var u models.User
		db.WithContext(c.Request.Context()).First(&u, "email = ?", "budi@example.test")
		c.Status(500)
	})
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/users/7?token=abc", nil))
	if err := Span(context.Background(), "job x", func(context.Context) error { return errors.New("y") }); err == nil {
		t.Error("the error of a job is lost")
	}

	spans := map[string]trace.ReadOnlySpan{}
	for _, s := range recorder.Ended() {
		spans[s.Name()] = s
		for _, a := range s.Attributes() {
			if v := a.Value.Emit(); strings.Contains(v, "budi") || strings.Contains(v, "abc") {
				t.Errorf("%s reveals %s=%s", s.Name(), a.Key, v)
			}
		}
	}
	request, query := spans["GET /users/:id"], spans["db select"]
	if request == nil || query == nil || spans["job x"] == nil {
		t.Fatalf("spans = %v", spans)
	}
	if query.Parent().SpanID() != request.SpanContext().SpanID() || request.Status().Code.String() != "Error" {
		t.Error("the query is not part of the request, or its failure is missing")
	}
}

func TestStartTracing(t *testing.T) {
	got := make(chan struct{}, 10)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/traces" {
			got <- struct{}{}
		}
	}))
	defer collector.Close()
	finish, err := StartTracing(context.Background(), collector.URL, "test", 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { otel.SetTracerProvider(trace.NewTracerProvider()) })
	_ = Span(context.Background(), "x", func(context.Context) error { return nil })
	if err := finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Error("the collector received nothing")
	}
}

func TestErrorReports(t *testing.T) {
	reports := make(chan string, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reports <- string(body)
	}))
	defer server.Close()
	finish, err := StartSentry(strings.Replace(server.URL, "http://", "http://public@", 1)+"/1", "test", "v1")
	if err != nil {
		t.Fatal(err)
	}
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	slog.SetDefault(slog.New(SentryHandler{slog.NewTextHandler(io.Discard, nil)}).With("service", "api"))

	slog.Info("not an error")
	engine := gin.New()
	engine.POST("/client-errors", ClientErrors(ratelimit.New(nil)))
	send := func(message string) int {
		body, _ := json.Marshal(map[string]string{"message": message, "stack": "at https://temu.example/assets/a.js?token=abc", "page": "/reset-password?token=abc"})
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("POST", "/client-errors", strings.NewReader(string(body))))
		return w.Code
	}
	if code := send("budi@example.test has no 081234567890"); code != 204 {
		t.Fatalf("report = %d", code)
	}
	finish()
	select {
	case report := <-reports:
		if !strings.Contains(report, "[email] has no [phone]") || !strings.Contains(report, `"release":"v1"`) || strings.Contains(report, "abc") || strings.Contains(report, "budi@") {
			t.Errorf("report = %s", report)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing was sent")
	}
	if len(reports) != 0 {
		t.Errorf("%d more reports", len(reports))
	}
	if send("") != 400 {
		t.Error("an empty report is accepted")
	}
	last := 0
	for range 25 {
		last = send("x")
	}
	if last != 429 {
		t.Errorf("reports are not limited: %d", last)
	}
}

func TestScrub(t *testing.T) {
	for in, want := range map[string]string{
		"to budi.s+x@mail.example.co.id now":           "to [email] now",
		"Bearer eyJhbGciOi.eyJzdWIi.c2ln-_":            "Bearer [token]",
		"GET /x?code=4/abc&state=xyz":                  "GET /x?code=[removed]&state=[removed]",
		"/api/calendar/Zm9v.ics failed":                "/api/calendar/[removed] failed",
		"call +6281234567890 or 0812 for booking 1234": "call [phone] or 0812 for booking 1234",
	} {
		if got := Scrub(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

package live_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/live"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

// replica runs one API process with the limits of the real server.
func replica(t *testing.T, db *gorm.DB) (url string, hub *live.Hub, stop func()) {
	t.Helper()
	hub = live.NewHub(testutil.URL(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if err := hub.Listen(ctx); err != nil {
				t.Logf("listener restarts: %v", err)
				time.Sleep(50 * time.Millisecond)
			}
		}
	}()
	engine := gin.New()
	live.NewHandlers(hub, authtest.Providers{DB: db}).Register(engine.Group("/api"))
	server := httptest.NewUnstartedServer(engine)
	server.Config.ReadTimeout, server.Config.WriteTimeout = 300*time.Millisecond, 300*time.Millisecond
	server.Start()
	stop = func() { cancel(); <-done }
	t.Cleanup(func() { stop(); server.Close() })
	return server.URL, hub, stop
}

// page opens a stream and reports its events; the channel closes with it.
func page(t *testing.T, url, provider string) <-chan string {
	t.Helper()
	res, err := http.Get(url + "/api/providers/" + provider + "/availability/stream")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream = %d %v", res.StatusCode, res.Header)
	}
	events := make(chan string, 100)
	go func() {
		defer close(events)
		for lines := bufio.NewScanner(res.Body); lines.Scan(); {
			if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				events <- name
			}
		}
	}()
	return events
}

func expect(t *testing.T, what string, events <-chan string) {
	t.Helper()
	select {
	case e, ok := <-events:
		if !ok || e != "change" {
			t.Fatalf("%s: got %q, open %v", what, e, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: no event", what)
	}
}

func silent(t *testing.T, what string, events <-chan string) {
	t.Helper()
	select {
	case e, ok := <-events:
		t.Fatalf("%s: got %q, open %v", what, e, ok)
	case <-time.After(600 * time.Millisecond):
	}
}

func TestEveryReplicaHearsAboutChanges(t *testing.T) {
	db := testutil.DB(t)
	owner := testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	other := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	one, hub, _ := replica(t, db)
	two, _, _ := replica(t, db)
	a, b, elsewhere := page(t, one, p.ID), page(t, two, p.ID), page(t, one, other.ID)
	// Opening the page may coincide with the listener starting, which counts as
	// news. Longer than the timeouts of the server, which must not end a stream.
	time.Sleep(700 * time.Millisecond)
	for _, events := range []<-chan string{a, b, elsewhere} {
		for len(events) > 0 {
			<-events
		}
	}

	booking := testutil.CreateBooking(t, db, owner.ID, p.ID, nil, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	expect(t, "a new booking, same replica", a)
	expect(t, "a new booking, other replica", b)
	silent(t, "another business", elsewhere)

	changes := map[string]func(tx *gorm.DB) error{
		"cancelled": func(tx *gorm.DB) error {
			return tx.Model(booking).Update("status", models.BookingStatusCancelled).Error
		},
		"hours": func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO availability_schedules (provider_id, staff_id, day_of_week, start_time, end_time) SELECT provider_id, id, 1, '09:00', '10:00' FROM staff WHERE provider_id = ?", p.ID).Error
		},
		"a day off": func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO availability_exceptions (provider_id, date) VALUES (?, '2035-01-07')", p.ID).Error
		},
		"a person": func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO staff (provider_id, name) VALUES (?, 'B')", p.ID).Error
		},
		"the rules": func(tx *gorm.DB) error {
			return tx.Exec("UPDATE service_providers SET buffer_minutes = 5 WHERE id = ?", p.ID).Error
		},
	}
	for name, change := range changes {
		if err := change(db); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		expect(t, name, b)
	}
	silent(t, "one event per change", b)

	// What is rolled back never happened, and other columns are no news.
	tx := db.Begin()
	changes["the rules"](tx)
	tx.Rollback()
	db.Exec("UPDATE bookings SET customer_notes = 'x'")
	db.Exec("UPDATE service_providers SET description = 'x'")
	silent(t, "nothing happened", b)

	if n := hub.Streams(); n != 2 {
		t.Errorf("%d streams, want 2", n)
	}
}

func TestStreamsSurviveALostConnection(t *testing.T) {
	db := testutil.DB(t)
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	url, _, stop := replica(t, db)
	events := page(t, url, p.ID)
	time.Sleep(500 * time.Millisecond)
	for len(events) > 0 {
		<-events
	}
	var ended int64
	if err := db.Raw("SELECT COUNT(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname = current_database() AND query LIKE 'LISTEN%'").Scan(&ended).Error; err != nil || ended != 1 {
		t.Fatalf("ended %d listeners, %v", ended, err)
	}
	// Changes may have been missed, so reconnecting is news in itself.
	expect(t, "after reconnecting", events)
	db.Exec("UPDATE service_providers SET buffer_minutes = 5 WHERE id = ?", p.ID)
	expect(t, "a change afterwards", events)

	// A shutdown must not wait for open pages.
	stop()
	select {
	case _, ok := <-events:
		if ok {
			t.Error("an event during shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Error("the stream is still open after shutdown")
	}
}

func TestStreamsAreLimited(t *testing.T) {
	db := testutil.DB(t)
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	url, hub, _ := replica(t, db)
	path := url + "/api/providers/" + p.ID + "/availability/stream"
	for range 60 {
		page(t, url, p.ID)
	}
	res, err := http.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 503 || hub.Streams() != 60 {
		t.Errorf("stream 61 of one address = %d with %d open", res.StatusCode, hub.Streams())
	}
	db.Model(p).Update("status", models.ProviderSuspended)
	for _, id := range []string{p.ID, "x"} {
		if res, err := http.Get(url + "/api/providers/" + id + "/availability/stream"); err != nil || res.StatusCode != 404 {
			t.Errorf("stream of %s = %v %v", id, res.StatusCode, err)
		}
	}
}

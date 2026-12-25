// Package live tells open pages at once when a calendar changed. PostgreSQL
// carries the news to every API process (LISTEN/NOTIFY, sent by triggers), and
// each process passes it on to the pages connected to it. The news carries no
// data: a page asks the ordinary endpoints again.
package live

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ratelimit"
)

const (
	channel = "availability"
	// checkEvery is how often a quiet database connection is tested.
	checkEvery = time.Minute

	maxStreams      = 5000
	maxStreamsPerIP = 60 // mobile operators put many people behind one address

	// heartbeat keeps proxies from closing a quiet stream and finds pages that
	// are gone.
	heartbeat = 25 * time.Second
	// lifetime ends a stream now and then; the browser reconnects by itself.
	// Pages spread over the replicas again after a deployment.
	lifetime     = 15 * time.Minute
	writeTimeout = 10 * time.Second
	// quiet collects changes that come together, such as a new week.
	quiet = 200 * time.Millisecond
)

// ErrTooManyStreams makes the page fall back to asking now and then.
var ErrTooManyStreams = apierr.New(http.StatusServiceUnavailable, "too_many_streams", "live updates are not available right now")

// Hub connects the news of the database with the open pages of this process.
type Hub struct {
	databaseURL string

	mu    sync.Mutex
	pages map[string]map[chan struct{}]struct{}
	perIP map[string]int
	total int
	// stop is closed when the process shuts down.
	stop     chan struct{}
	stopOnce sync.Once
}

func NewHub(databaseURL string) *Hub {
	return &Hub{databaseURL: databaseURL, pages: map[string]map[chan struct{}]struct{}{}, perIP: map[string]int{}, stop: make(chan struct{})}
}

// Listen receives the news until ctx ends, and then ends every stream. It
// returns an error when the connection breaks; the caller starts it again.
func (h *Hub) Listen(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		h.stopOnce.Do(func() { close(h.stop) })
	}()
	conn, err := pgx.Connect(ctx, h.databaseURL)
	if err != nil {
		return fmt.Errorf("connect for live updates: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "LISTEN "+channel); err != nil {
		return fmt.Errorf("listen for live updates: %w", err)
	}
	// Whatever happened while nobody was listening is news too.
	h.publishAll()
	for {
		wait, cancel := context.WithTimeout(ctx, checkEvery)
		n, err := conn.WaitForNotification(wait)
		quietMinute := wait.Err() != nil
		cancel()
		switch {
		case err == nil:
			h.publish(n.Payload)
		case ctx.Err() != nil:
			return nil
		case quietMinute:
			if err := conn.Ping(ctx); err != nil {
				return fmt.Errorf("live updates connection: %w", err)
			}
		default:
			return fmt.Errorf("live updates connection: %w", err)
		}
	}
}

func wake(page chan struct{}) {
	select {
	case page <- struct{}{}:
	default: // it has not handled the last news yet
	}
}

func (h *Hub) publish(providerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for page := range h.pages[providerID] {
		wake(page)
	}
}

func (h *Hub) publishAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, pages := range h.pages {
		for page := range pages {
			wake(page)
		}
	}
}

// subscribe registers a page. leave must be called when it is gone.
func (h *Hub) subscribe(providerID, ip string) (news <-chan struct{}, leave func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= maxStreams || h.perIP[ip] >= maxStreamsPerIP {
		return nil, nil, false
	}
	page := make(chan struct{}, 1)
	if h.pages[providerID] == nil {
		h.pages[providerID] = map[chan struct{}]struct{}{}
	}
	h.pages[providerID][page] = struct{}{}
	h.perIP[ip]++
	h.total++
	return page, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.pages[providerID], page)
		if len(h.pages[providerID]) == 0 {
			delete(h.pages, providerID)
		}
		if h.perIP[ip]--; h.perIP[ip] == 0 {
			delete(h.perIP, ip)
		}
		h.total--
	}, true
}

// Streams is the number of connected pages.
func (h *Hub) Streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.total
}

type Handlers struct {
	hub       *Hub
	providers auth.ProviderLookup
}

func NewHandlers(hub *Hub, providers auth.ProviderLookup) *Handlers {
	return &Handlers{hub: hub, providers: providers}
}

func (h *Handlers) Register(rg *gin.RouterGroup) {
	rg.GET("/providers/:providerId/availability/stream", h.Stream)
}

// Stream sends an event whenever the calendar of a business changes, as
// server-sent events.
func (h *Handlers) Stream(c *gin.Context) {
	p, err := h.providers.GetProvider(c.Param("providerId"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	if !p.Bookable() {
		apierr.Respond(c, auth.ErrProviderNotFound)
		return
	}
	news, leave, ok := h.hub.subscribe(p.ID, ratelimit.Client(c))
	if !ok {
		apierr.Respond(c, ErrTooManyStreams)
		return
	}
	defer leave()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("X-Accel-Buffering", "no") // Nginx must not hold events back
	c.Status(http.StatusOK)
	out := http.NewResponseController(c.Writer)
	// The limits of the server are for ordinary answers.
	_ = out.SetReadDeadline(time.Time{})
	send := func(text string) bool {
		_ = out.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := c.Writer.WriteString(text); err != nil {
			return false
		}
		return out.Flush() == nil
	}
	if !send("retry: 5000\n\n") {
		return
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	end := time.NewTimer(lifetime)
	defer end.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-h.hub.stop:
			return
		case <-end.C:
			return
		case <-beat.C:
			if !send(": still here\n\n") {
				return
			}
		case <-news:
			time.Sleep(quiet)
			select {
			case <-news:
			default:
			}
			if !send("event: change\ndata: {}\n\n") {
				return
			}
		}
	}
}

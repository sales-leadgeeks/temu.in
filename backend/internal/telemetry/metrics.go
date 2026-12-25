// Package telemetry makes a running installation observable: Prometheus metrics,
// optional traces, and optional error reports. None of them carries personal
// data: routes are patterns, and queries, bodies and headers are left out.
package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const namespace = "temu"

// Metrics are what one process measures.
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.HistogramVec
	jobs     *prometheus.HistogramVec
	jobDone  *prometheus.GaugeVec
	outgoing *prometheus.HistogramVec
}

func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: namespace, Name: "http_request_duration_seconds", Help: "Answered requests by route pattern and status.",
			Buckets: []float64{.01, .025, .05, .1, .2, .3, .5, 1, 2.5, 5, 10}}, []string{"method", "route", "status"}),
		jobs: prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: namespace, Name: "job_duration_seconds", Help: "Runs of background jobs.",
			Buckets: []float64{.01, .05, .1, .5, 1, 5, 15, 60, 300}}, []string{"name", "result"}),
		jobDone: prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: namespace, Name: "job_last_success_timestamp_seconds", Help: "When a background job last finished without an error."}, []string{"name"}),
		outgoing: prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: namespace, Name: "outgoing_request_duration_seconds", Help: "Calls to other services.",
			Buckets: []float64{.05, .1, .25, .5, 1, 2.5, 5, 10, 15}}, []string{"service", "result"}),
	}
	m.registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), m.requests, m.jobs, m.jobDone, m.outgoing)
	return m
}

// Watch adds what the database and Redis know. Either may be nil.
func (m *Metrics) Watch(db *gorm.DB, cache *redis.Client) {
	if db != nil {
		if pool, err := db.DB(); err == nil {
			m.registry.MustRegister(collectors.NewDBStatsCollector(pool, namespace))
		}
		m.registry.MustRegister(&business{db: db, context: context.Background()})
	}
	if cache != nil {
		m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Namespace: namespace, Name: "cache_up", Help: "1 while Redis answers."}, func() float64 {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if cache.Ping(ctx).Err() != nil {
				return 0
			}
			return 1
		}))
		stat := func(name, help string, value func(*redis.PoolStats) uint32) prometheus.Collector {
			return prometheus.NewCounterFunc(prometheus.CounterOpts{Namespace: namespace, Name: name, Help: help}, func() float64 { return float64(value(cache.PoolStats())) })
		}
		m.registry.MustRegister(stat("cache_pool_timeouts_total", "Waits for a Redis connection that took too long.", func(s *redis.PoolStats) uint32 { return s.Timeouts }))
	}
}

// Handler serves the metrics. It belongs on a port that is not public.
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{Registry: m.registry, Timeout: 10 * time.Second}))
	return mux
}

// Middleware measures every request.
func (m *Metrics) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "none" // never the path: strangers choose it, and it may hold a secret
		}
		if route == "/api/providers/:providerId/availability/stream" {
			return // stays open for minutes by design
		}
		m.requests.WithLabelValues(c.Request.Method, route, strconv.Itoa(c.Writer.Status())).Observe(time.Since(start).Seconds())
	}
}

// Expect starts the clock for a job, so that one which never succeeds is noticed
// too.
func (m *Metrics) Expect(name string) { m.jobDone.WithLabelValues(name).SetToCurrentTime() }

// Job observes one finished run of a background job.
func (m *Metrics) Job(name string, elapsed time.Duration, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	} else {
		m.jobDone.WithLabelValues(name).SetToCurrentTime()
	}
	m.jobs.WithLabelValues(name, result).Observe(elapsed.Seconds())
}

// business asks the database for the state of bookings and money when Prometheus
// does. Every replica reports the same numbers, so take the maximum, not the sum.
type business struct {
	db      *gorm.DB
	context context.Context
}

func describe(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc(namespace+"_"+name, help, labels, nil)
}

var (
	bookingsDesc   = describe("bookings_last_day", "Bookings made in the last 24 hours by their state now.", "status")
	paymentsDesc   = describe("payments_last_day", "Payment attempts of the last 24 hours by their state now.", "status")
	outboxDesc     = describe("outbox_messages", "Messages that are not delivered.", "channel", "status")
	outboxAgeDesc  = describe("outbox_oldest_seconds", "How long the oldest deliverable message has been waiting.", "channel")
	refundsDesc    = describe("refunds_open", "Refunds that are not finished.", "status")
	payoutsDesc    = describe("payouts_open", "Payouts an administrator still has to transfer.")
	uncheckedDesc  = describe("payments_overdue_checks", "Open payments whose check with Midtrans is more than ten minutes late.")
	overdueDesc    = describe("holds_overdue", "Unpaid bookings that should have ended more than five minutes ago.")
	collectionDesc = describe("business_metrics_up", "1 when the numbers of the database could be read.")
)

func (b *business) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{bookingsDesc, paymentsDesc, outboxDesc, outboxAgeDesc, refundsDesc, payoutsDesc, uncheckedDesc, overdueDesc, collectionDesc} {
		ch <- d
	}
}

// collectTimeout keeps a slow database from piling up scrapes.
const collectTimeout = 5 * time.Second

func (b *business) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(b.context, collectTimeout)
	defer cancel()
	up := 1.0
	for _, q := range []struct {
		desc *prometheus.Desc
		sql  string
	}{
		{bookingsDesc, `SELECT COUNT(*) AS value, status AS a FROM bookings WHERE created_at > NOW() - INTERVAL '1 day' AND NOT is_offer GROUP BY status`},
		{paymentsDesc, `SELECT COUNT(*) AS value, status AS a FROM payments WHERE created_at > NOW() - INTERVAL '1 day' GROUP BY status`},
		{outboxDesc, `SELECT COUNT(*) AS value, channel AS a, status AS b FROM notifications WHERE status IN ('pending', 'retry', 'processing', 'dead_letter') GROUP BY channel, status`},
		{outboxAgeDesc, `SELECT EXTRACT(EPOCH FROM NOW() - MIN(created_at)) AS value, channel AS a FROM notifications WHERE status IN ('pending', 'retry', 'processing') GROUP BY channel`},
		{refundsDesc, `SELECT COUNT(*) AS value, status AS a FROM refunds WHERE status IN ('pending', 'processing', 'manual_required') GROUP BY status`},
		{payoutsDesc, `SELECT COUNT(*) AS value FROM payouts WHERE status = 'pending'`},
		{uncheckedDesc, `SELECT COUNT(*) AS value FROM payments WHERE next_check_at < NOW() - INTERVAL '10 minutes'`},
		{overdueDesc, `SELECT COUNT(*) AS value FROM bookings WHERE status = 'pending' AND expires_at < NOW() - INTERVAL '5 minutes'`},
	} {
		var rows []struct {
			Value float64
			A, B  string
		}
		if err := b.db.WithContext(ctx).Raw(q.sql).Scan(&rows).Error; err != nil {
			slog.WarnContext(ctx, "read business metrics failed", "error", err)
			up = 0
			break
		}
		for _, r := range rows {
			var labels []string
			for _, l := range []string{r.A, r.B} {
				if l != "" {
					labels = append(labels, l)
				}
			}
			ch <- prometheus.MustNewConstMetric(q.desc, prometheus.GaugeValue, r.Value, labels...)
		}
	}
	ch <- prometheus.MustNewConstMetric(collectionDesc, prometheus.GaugeValue, up)
}

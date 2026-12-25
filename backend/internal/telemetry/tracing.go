package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

// tracer does nothing until StartTracing has been called.
func tracer() oteltrace.Tracer { return otel.Tracer("temu.in/backend") }

// StartTracing sends traces to an OpenTelemetry collector. The exporter reads the
// standard OTEL_EXPORTER_OTLP_* variables for headers and certificates. share is
// the part of requests that is traced, 0 to 1. The returned function sends what
// is left.
func StartTracing(ctx context.Context, endpoint, environment string, share float64) (func(context.Context) error, error) {
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(strings.TrimRight(endpoint, "/")+"/v1/traces"))
	if err != nil {
		return nil, fmt.Errorf("create trace exporter: %w", err)
	}
	provider := trace.NewTracerProvider(
		trace.WithBatcher(exporter),
		trace.WithSampler(trace.ParentBased(trace.TraceIDRatioBased(share))),
		trace.WithResource(resource.NewSchemaless(attribute.String("service.name", "temu-api"), attribute.String("deployment.environment.name", environment))),
	)
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return provider.Shutdown, nil
}

// Trace makes a span for every request, named after its route pattern. Traces
// sent by browsers are not continued: strangers could force them.
func Trace() gin.HandlerFunc {
	return func(c *gin.Context) {
		route := c.FullPath()
		if route == "" {
			route = "none"
		}
		ctx, span := tracer().Start(c.Request.Context(), c.Request.Method+" "+route, oteltrace.WithSpanKind(oteltrace.SpanKindServer),
			oteltrace.WithAttributes(attribute.String("http.request.method", c.Request.Method), attribute.String("http.route", route)))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		status := c.Writer.Status()
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, "")
		}
	}
}

// Span runs f in a span, for background jobs.
func Span(ctx context.Context, name string, f func(context.Context) error) error {
	ctx, span := tracer().Start(ctx, name)
	defer span.End()
	err := f(ctx)
	if err != nil {
		span.SetStatus(codes.Error, "")
	}
	return err
}

type transport struct {
	service string
	metrics *Metrics
	next    http.RoundTripper
}

// Client is an HTTP client for one other service, measured and traced. Only the
// name of the service is recorded: addresses can contain order numbers.
func (m *Metrics) Client(service string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &transport{service: service, metrics: m, next: http.DefaultTransport}}
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, span := tracer().Start(r.Context(), t.service, oteltrace.WithSpanKind(oteltrace.SpanKindClient), oteltrace.WithAttributes(attribute.String("http.request.method", r.Method)))
	defer span.End()
	start := time.Now()
	res, err := t.next.RoundTrip(r.WithContext(ctx))
	result := "error"
	if err == nil {
		result = fmt.Sprintf("%dxx", res.StatusCode/100)
		span.SetAttributes(attribute.Int("http.response.status_code", res.StatusCode))
	}
	if err != nil || res.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, "")
	}
	t.metrics.outgoing.WithLabelValues(t.service, result).Observe(time.Since(start).Seconds())
	return res, err
}

const spanKey = "telemetry:span"

// TraceQueries makes a span for every database call, with the operation and the
// table but not the query.
func TraceQueries(db *gorm.DB) error {
	before := func(operation string) func(*gorm.DB) {
		return func(tx *gorm.DB) {
			if !oteltrace.SpanFromContext(tx.Statement.Context).IsRecording() {
				return
			}
			_, span := tracer().Start(tx.Statement.Context, "db "+operation, oteltrace.WithSpanKind(oteltrace.SpanKindClient))
			tx.InstanceSet(spanKey, span)
		}
	}
	after := func(tx *gorm.DB) {
		v, ok := tx.InstanceGet(spanKey)
		if !ok {
			return
		}
		span := v.(oteltrace.Span)
		span.SetAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.collection.name", tx.Statement.Table), attribute.Int64("db.response.returned_rows", tx.RowsAffected))
		if tx.Error != nil && !errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
	c := db.Callback()
	return errors.Join(
		c.Create().Before("gorm:create").Register("telemetry:before_create", before("insert")), c.Create().After("gorm:create").Register("telemetry:after_create", after),
		c.Query().Before("gorm:query").Register("telemetry:before_query", before("select")), c.Query().After("gorm:query").Register("telemetry:after_query", after),
		c.Update().Before("gorm:update").Register("telemetry:before_update", before("update")), c.Update().After("gorm:update").Register("telemetry:after_update", after),
		c.Delete().Before("gorm:delete").Register("telemetry:before_delete", before("delete")), c.Delete().After("gorm:delete").Register("telemetry:after_delete", after),
		c.Row().Before("gorm:row").Register("telemetry:before_row", before("query")), c.Row().After("gorm:row").Register("telemetry:after_row", after),
		c.Raw().Before("gorm:raw").Register("telemetry:before_raw", before("exec")), c.Raw().After("gorm:raw").Register("telemetry:after_raw", after),
	)
}

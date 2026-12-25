// Package report answers questions about many bookings at once: analytics,
// customer lists and exports.
package report

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

type Service struct {
	db  *gorm.DB
	now func() time.Time
}

func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Range is a pair of inclusive dates.
type Range struct{ From, To time.Time }

func (r Range) args(extra map[string]any) map[string]any {
	out := map[string]any{"from": r.From.Format(localtime.DateLayout), "to": r.To.Format(localtime.DateLayout)}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// Totals count a provider's appointments in a period and what they brought in.
type Totals struct {
	Bookings  int64 `json:"bookings"`
	Completed int64 `json:"completed"`
	Upcoming  int64 `json:"upcoming"`
	Cancelled int64 `json:"cancelled"`
	NoShow    int64 `json:"no_show"`
	Customers int64 `json:"customers"`
	// OnlineRevenue is money received through Temu.in minus refunds, plus the
	// discounts Temu.in bears.
	OnlineRevenue int64 `json:"online_revenue"`
	// Fees is what Temu.in keeps of it.
	Fees int64 `json:"fees"`
	// ManualRevenue is the price of appointments the provider entered, which
	// were paid outside Temu.in.
	ManualRevenue int64 `json:"manual_revenue"`
}

type Day struct {
	Date     string `json:"date"`
	Bookings int64  `json:"bookings"`
	Revenue  int64  `json:"revenue"`
}

type ServiceTotal struct {
	ServiceName string `json:"service_name"`
	Bookings    int64  `json:"bookings"`
	Revenue     int64  `json:"revenue"`
}

type Analytics struct {
	Totals   Totals         `json:"totals"`
	Days     []Day          `json:"days"`
	Services []ServiceTotal `json:"services"`
}

// providerBookings selects one provider's appointments by appointment date.
// kept is what a booking brought in online: payments minus refunds, plus the
// discount when Temu.in bears it. fee is the share of Temu.in.
const providerBookings = `WITH b AS (
	SELECT k.*,
		COALESCE((SELECT SUM(p.received_amount) FROM payments p WHERE p.booking_id = k.id AND p.status IN ('succeeded', 'refunded')), 0)
		- COALESCE((SELECT SUM(r.amount) FROM refunds r WHERE r.booking_id = k.id AND r.status <> 'dismissed'), 0)
		+ COALESCE((SELECT SUM(e.amount) FROM ledger_entries e WHERE e.booking_id = k.id AND e.kind = 'subsidy'), 0) AS kept,
		-COALESCE((SELECT SUM(e.amount) FROM ledger_entries e WHERE e.booking_id = k.id AND e.kind = 'fee'), 0) AS fee,
		CASE WHEN k.source = 'manual' AND k.status IN ('confirmed', 'completed') THEN k.price ELSE 0 END AS manual,
		k.status IN ('confirmed', 'completed', 'no_show') AS counts
	FROM bookings k
	WHERE k.provider_id = @provider AND k.deleted_at IS NULL AND NOT k.is_offer AND k.booking_date BETWEEN @from AND @to
) `

func (s *Service) Provider(ctx context.Context, providerID string, r Range) (*Analytics, error) {
	db := s.db.WithContext(ctx)
	args := r.args(map[string]any{"provider": providerID, "now": s.now()})
	out := &Analytics{Days: []Day{}, Services: []ServiceTotal{}}
	if err := db.Raw(providerBookings+`SELECT
			COUNT(*) FILTER (WHERE counts) AS bookings,
			COUNT(*) FILTER (WHERE status = 'completed') AS completed,
			COUNT(*) FILTER (WHERE status = 'confirmed' AND ends_at > @now) AS upcoming,
			COUNT(*) FILTER (WHERE status = 'cancelled') AS cancelled,
			COUNT(*) FILTER (WHERE status = 'no_show') AS no_show,
			COUNT(DISTINCT COALESCE('u' || user_id, 'm' || LOWER(customer_name) || customer_phone)) FILTER (WHERE counts) AS customers,
			COALESCE(SUM(kept), 0)::bigint AS online_revenue, COALESCE(SUM(manual), 0)::bigint AS manual_revenue, COALESCE(SUM(fee), 0)::bigint AS fees
		FROM b`, args).Scan(&out.Totals).Error; err != nil {
		return nil, fmt.Errorf("sum bookings: %w", err)
	}
	if err := db.Raw(providerBookings+`SELECT TO_CHAR(d, 'YYYY-MM-DD') AS date, COUNT(b.id) FILTER (WHERE counts) AS bookings, COALESCE(SUM(kept + manual), 0)::bigint AS revenue
		FROM generate_series(CAST(@from AS date), CAST(@to AS date), INTERVAL '1 day') d LEFT JOIN b ON b.booking_date = d::date GROUP BY d ORDER BY d`, args).Scan(&out.Days).Error; err != nil {
		return nil, fmt.Errorf("sum bookings per day: %w", err)
	}
	if err := db.Raw(providerBookings+`SELECT service_name, COUNT(*) FILTER (WHERE counts) AS bookings, COALESCE(SUM(kept + manual), 0)::bigint AS revenue
		FROM b GROUP BY service_name HAVING COUNT(*) FILTER (WHERE counts) > 0 ORDER BY bookings DESC, service_name LIMIT 20`, args).Scan(&out.Services).Error; err != nil {
		return nil, fmt.Errorf("sum bookings per service: %w", err)
	}
	return out, nil
}

// Customer is somebody who booked with a provider. Walk-ins are told apart by
// name and phone number.
type Customer struct {
	Name        string     `json:"name"`
	Phone       string     `json:"phone"`
	HasAccount  bool       `json:"has_account"`
	Bookings    int64      `json:"bookings"`
	Completed   int64      `json:"completed"`
	NoShow      int64      `json:"no_show"`
	LastVisitAt *time.Time `json:"last_visit_at,omitempty"`
	NextVisitAt *time.Time `json:"next_visit_at,omitempty"`
}

func (s *Service) Customers(ctx context.Context, providerID, query string, page, limit int) ([]Customer, int64, error) {
	db := s.db.WithContext(ctx)
	args := map[string]any{"provider": providerID, "now": s.now(), "limit": limit, "offset": (page - 1) * limit,
		"term": database.Contains(query)}
	const people = `FROM (SELECT COALESCE('u' || user_id, 'm' || LOWER(TRIM(customer_name)) || '|' || customer_phone) AS person, *
			FROM bookings WHERE provider_id = @provider AND deleted_at IS NULL AND status IN ('confirmed', 'completed', 'no_show') AND customer_name <> '') b
		GROUP BY person HAVING BOOL_OR(customer_name ILIKE @term OR customer_phone ILIKE @term)`
	var total int64
	if err := db.Raw(`SELECT COUNT(*) FROM (SELECT person `+people+`) t`, args).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count customers: %w", err)
	}
	out := []Customer{}
	err := db.Raw(`SELECT (ARRAY_AGG(customer_name ORDER BY starts_at DESC))[1] AS name,
			(ARRAY_AGG(customer_phone ORDER BY customer_phone = '', starts_at DESC))[1] AS phone,
			BOOL_OR(user_id IS NOT NULL) AS has_account, COUNT(*) AS bookings,
			COUNT(*) FILTER (WHERE status = 'completed') AS completed, COUNT(*) FILTER (WHERE status = 'no_show') AS no_show,
			MAX(starts_at) FILTER (WHERE status = 'completed') AS last_visit_at,
			MIN(starts_at) FILTER (WHERE status = 'confirmed' AND starts_at > @now) AS next_visit_at `+people+`
		ORDER BY MAX(starts_at) DESC, person LIMIT @limit OFFSET @offset`, args).Scan(&out).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list customers: %w", err)
	}
	return out, total, nil
}

// Overview is the platform's activity in a period, in Jakarta time, plus what
// waits for an administrator now.
type Overview struct {
	NewUsers     int64 `json:"new_users"`
	NewProviders int64 `json:"new_providers"`
	Bookings     int64 `json:"bookings"`
	Completed    int64 `json:"completed"`
	Cancelled    int64 `json:"cancelled"`
	Received     int64 `json:"received"`
	Refunded     int64 `json:"refunded"`
	Days         []Day `json:"days" gorm:"-"`
	Waiting      struct {
		Providers     int64 `json:"providers"`
		Refunds       int64 `json:"refunds"`
		Notifications int64 `json:"notifications"`
	} `json:"waiting" gorm:"-"`
}

func (s *Service) Overview(ctx context.Context, r Range) (*Overview, error) {
	db := s.db.WithContext(ctx)
	args := map[string]any{
		"start": localtime.Instant(r.From, time.Time{}, localtime.Jakarta), "end": localtime.Instant(r.To.AddDate(0, 0, 1), time.Time{}, localtime.Jakarta),
		"first": r.From.Format(localtime.DateLayout), "last": r.To.Format(localtime.DateLayout), "zone": localtime.Jakarta,
	}
	out := &Overview{Days: []Day{}}
	if err := db.Raw(`SELECT
			(SELECT COUNT(*) FROM users WHERE created_at >= @start AND created_at < @end) AS new_users,
			(SELECT COUNT(*) FROM service_providers WHERE created_at >= @start AND created_at < @end) AS new_providers,
			(SELECT COUNT(*) FROM bookings WHERE created_at >= @start AND created_at < @end AND status <> 'expired' AND NOT is_offer) AS bookings,
			(SELECT COUNT(*) FROM bookings WHERE completed_at >= @start AND completed_at < @end AND status = 'completed') AS completed,
			(SELECT COUNT(*) FROM bookings WHERE cancelled_at >= @start AND cancelled_at < @end AND status = 'cancelled' AND NOT is_offer) AS cancelled,
			(SELECT COALESCE(SUM(received_amount), 0)::bigint FROM payments WHERE paid_at >= @start AND paid_at < @end AND status IN ('succeeded', 'refunded')) AS received,
			(SELECT COALESCE(SUM(amount), 0)::bigint FROM refunds WHERE completed_at >= @start AND completed_at < @end AND status = 'succeeded') AS refunded`,
		args).Scan(out).Error; err != nil {
		return nil, fmt.Errorf("sum activity: %w", err)
	}
	if err := db.Raw(`SELECT TO_CHAR(d, 'YYYY-MM-DD') AS date, COALESCE(b.n, 0) AS bookings, COALESCE(p.amount, 0)::bigint AS revenue
		FROM generate_series(CAST(@first AS date), CAST(@last AS date), INTERVAL '1 day') d
		LEFT JOIN (SELECT (created_at AT TIME ZONE @zone)::date AS day, COUNT(*) AS n FROM bookings
			WHERE created_at >= @start AND created_at < @end AND status <> 'expired' AND NOT is_offer GROUP BY 1) b ON b.day = d::date
		LEFT JOIN (SELECT (paid_at AT TIME ZONE @zone)::date AS day, SUM(received_amount) AS amount FROM payments
			WHERE paid_at >= @start AND paid_at < @end AND status IN ('succeeded', 'refunded') GROUP BY 1) p ON p.day = d::date
		ORDER BY d`, args).Scan(&out.Days).Error; err != nil {
		return nil, fmt.Errorf("sum activity per day: %w", err)
	}
	for _, q := range []struct {
		into  *int64
		model any
		where string
		arg   string
	}{
		{&out.Waiting.Providers, &models.ServiceProvider{}, "status = ?", models.ProviderPending},
		{&out.Waiting.Refunds, &models.Refund{}, "status = ?", models.RefundStatusManualRequired},
		{&out.Waiting.Notifications, &models.Notification{}, "status = ?", models.NotificationStatusDeadLetter},
	} {
		if err := db.Model(q.model).Where(q.where, q.arg).Count(q.into).Error; err != nil {
			return nil, fmt.Errorf("count waiting work: %w", err)
		}
	}
	return out, nil
}

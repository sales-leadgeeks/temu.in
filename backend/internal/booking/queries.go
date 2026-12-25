package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
)

func (s *Service) find(ctx context.Context, query string, args ...any) (*models.Booking, error) {
	var b models.Booking
	err := s.db.WithContext(ctx).Preload("User").Preload("ServiceProvider", models.WithDeleted).Preload("Staff", models.WithDeleted).Preload("Payment").Preload("PromoCode").Where(query, args...).First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load booking: %w", err)
	}
	return &b, nil
}

// GetForCustomer returns one of the customer's own bookings.
func (s *Service) GetForCustomer(ctx context.Context, id, userID uint) (*models.Booking, error) {
	return s.find(ctx, "id = ? AND user_id = ?", id, userID)
}

// Get returns any booking. Callers check access.
func (s *Service) Get(ctx context.Context, id uint) (*models.Booking, error) {
	return s.find(ctx, "id = ?", id)
}

// refunds returns what has been paid back or is on its way, per booking.
func (s *Service) refunds(ctx context.Context, bookingIDs []uint) (map[uint]models.Refund, error) {
	var rows []models.Refund
	if err := s.db.WithContext(ctx).Where("booking_id IN ? AND status <> ?", bookingIDs, models.RefundStatusDismissed).Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load refunds: %w", err)
	}
	out := make(map[uint]models.Refund, len(rows))
	for _, r := range rows {
		out[*r.BookingID] = r
	}
	return out, nil
}

// notEndedOffer hides times that were offered from the waitlist and not taken.
const notEndedOffer = "NOT (is_offer AND status <> 'pending')"

// Scopes of a customer's booking list.
const (
	ScopeUpcoming = "upcoming"
	ScopePast     = "past"
)

func (s *Service) ListForCustomer(ctx context.Context, userID uint, scope string, page, limit int) ([]models.Booking, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Booking{}).Where("user_id = ?", userID).Where(notEndedOffer)
	order := "starts_at DESC, id DESC"
	active := []string{models.BookingStatusPending, models.BookingStatusConfirmed}
	switch scope {
	case ScopeUpcoming:
		q, order = q.Where("status IN ? AND ends_at > ?", active, s.now()), "starts_at, id"
	case ScopePast:
		q = q.Where("status NOT IN ? OR ends_at <= ?", active, s.now())
	}
	return list(q, order, page, limit)
}

// ProviderFilter selects a provider's bookings. Zero values match everything.
type ProviderFilter struct {
	Status  string
	StaffID string
	// Query matches the customer's name or phone, or the service.
	Query string
	// From and To are inclusive appointment dates.
	From, To    *time.Time
	Page, Limit int
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListForProvider returns bookings in calendar order when the filter has a
// start date, otherwise the latest first.
func (s *Service) ListForProvider(ctx context.Context, providerID string, f ProviderFilter) ([]models.Booking, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Booking{}).Where("provider_id = ?", providerID).Where(notEndedOffer)
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.StaffID != "" {
		q = q.Where("staff_id = ?", f.StaffID)
	}
	if term := strings.TrimSpace(f.Query); term != "" {
		like := "%" + likeEscaper.Replace(term) + "%"
		q = q.Where("(customer_name ILIKE ? OR customer_phone ILIKE ? OR service_name ILIKE ?)", like, like, like)
	}
	order := "starts_at DESC, id DESC"
	if f.From != nil {
		q, order = q.Where("booking_date >= ?", *f.From), "starts_at, id"
	}
	if f.To != nil {
		q = q.Where("booking_date <= ?", *f.To)
	}
	return list(q, order, f.Page, f.Limit)
}

// reviews returns the reviews of bookings, per booking.
func (s *Service) reviews(ctx context.Context, bookingIDs []uint) (map[uint]models.Review, error) {
	var rows []models.Review
	if err := s.db.WithContext(ctx).Preload("User").Where("booking_id IN ?", bookingIDs).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load reviews: %w", err)
	}
	out := make(map[uint]models.Review, len(rows))
	for _, r := range rows {
		out[r.BookingID] = r
	}
	return out, nil
}

func list(q *gorm.DB, order string, page, limit int) ([]models.Booking, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count bookings: %w", err)
	}
	var out []models.Booking
	if err := q.Preload("ServiceProvider", models.WithDeleted).Preload("Staff", models.WithDeleted).Preload("Payment").Preload("PromoCode").Order(order).Offset((page - 1) * limit).Limit(limit).Find(&out).Error; err != nil {
		return nil, 0, fmt.Errorf("list bookings: %w", err)
	}
	return out, total, nil
}

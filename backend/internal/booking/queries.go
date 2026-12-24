package booking

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
)

// Repository answers the questions other features ask about bookings.
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

// FindByIDForUser returns a booking only when it belongs to the customer.
func (r *Repository) FindByIDForUser(id, userID uint) (*models.Booking, error) {
	var b models.Booking
	if err := r.db.First(&b, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Service) find(ctx context.Context, query string, args ...any) (*models.Booking, error) {
	var b models.Booking
	err := s.db.WithContext(ctx).Preload("User").Preload("ServiceProvider").Preload("Payment").Where(query, args...).First(&b).Error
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

// Scopes of a customer's booking list.
const (
	ScopeUpcoming = "upcoming"
	ScopePast     = "past"
)

func (s *Service) ListForCustomer(ctx context.Context, userID uint, scope string, page, limit int) ([]models.Booking, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Booking{}).Where("user_id = ?", userID)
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

func (s *Service) ListForProvider(ctx context.Context, providerID, status string, page, limit int) ([]models.Booking, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Booking{}).Where("provider_id = ?", providerID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	return list(q, "starts_at DESC, id DESC", page, limit)
}

func list(q *gorm.DB, order string, page, limit int) ([]models.Booking, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count bookings: %w", err)
	}
	var out []models.Booking
	if err := q.Preload("ServiceProvider").Preload("Payment").Order(order).Offset((page - 1) * limit).Limit(limit).Find(&out).Error; err != nil {
		return nil, 0, fmt.Errorf("list bookings: %w", err)
	}
	return out, total, nil
}

// Stats sums up a provider's bookings. Revenue is money received minus money
// paid back.
func (s *Service) Stats(ctx context.Context, providerID string) (*models.ProviderStats, error) {
	var stats models.ProviderStats
	err := s.db.WithContext(ctx).Raw(`
		SELECT COUNT(*) AS total_bookings,
			COUNT(*) FILTER (WHERE status = 'pending') AS pending_bookings,
			COUNT(*) FILTER (WHERE status = 'completed') AS completed_bookings,
			COALESCE((SELECT SUM(p.received_amount) FROM payments p JOIN bookings pb ON pb.id = p.booking_id
				WHERE pb.provider_id = @provider AND p.status IN ('succeeded', 'refunded')), 0)
			- COALESCE((SELECT SUM(r.amount) FROM refunds r JOIN bookings rb ON rb.id = r.booking_id
				WHERE rb.provider_id = @provider AND r.status <> 'dismissed'), 0) AS total_revenue
		FROM bookings WHERE provider_id = @provider AND deleted_at IS NULL`, map[string]any{"provider": providerID}).Scan(&stats).Error
	return &stats, err
}

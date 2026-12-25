// Package payment owns everything about money: opening a payment at the
// gateway, settling it against its booking, reconciling lost notifications and
// refunds.
//
// Lock order, used by every transaction that touches more than one of them:
// customer account, provider, booking, payment, refund.
package payment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/ledger"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

var (
	ErrUnavailable    = apierr.New(http.StatusServiceUnavailable, "payment_unavailable", "payments are temporarily unavailable, please try again")
	ErrInProgress     = apierr.New(http.StatusConflict, "payment_in_progress", "the payment page is already being prepared, please try again in a moment")
	ErrPaymentUnknown = apierr.New(http.StatusNotFound, "payment_not_found", "payment not found")
)

const (
	// gatewayLock is how long one request may talk to the gateway about a
	// payment before another may take over.
	gatewayLock = 30 * time.Second
	// expiryGrace is how long after its deadline an unanswered payment is
	// written off when the gateway has never heard of it.
	expiryGrace = 15 * time.Minute
)

type Service struct {
	db       *gorm.DB
	provider Provider
	outbox   *notification.Outbox
	baseURL  string
	ledger   *ledger.Ledger
	now      func() time.Time
}

// NewService takes the web app's public origin, where customers return after
// paying.
func NewService(db *gorm.DB, provider Provider, outbox *notification.Outbox, baseURL string) *Service {
	return &Service{db: db, provider: provider, outbox: outbox, baseURL: baseURL, ledger: &ledger.Ledger{}, now: time.Now}
}

// WithLedger sets the fee of Temu.in; without it there is none.
func (s *Service) WithLedger(l *ledger.Ledger) *Service {
	s.ledger = l
	return s
}

// Ledger keeps the books of the bookings.
func (s *Service) Ledger() *ledger.Ledger { return s.ledger }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// maxPaymentWindow is the longest time a customer gets to finish one payment.
const maxPaymentWindow = 24 * time.Hour

func NewOrderID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("generate order id: %w", err)
	}
	return "temu_" + hex.EncodeToString(random[:]), nil
}

// Create saves a payment attempt for a booking inside the caller's
// transaction. Nothing has been sent to the gateway yet: call Open after the
// commit. The payment starts locked, so only the creating request opens it.
func (s *Service) Create(tx *gorm.DB, b *models.Booking) (*models.Payment, error) {
	orderID, err := NewOrderID()
	if err != nil {
		return nil, err
	}
	now := s.now()
	expires := b.ExpiresAt
	if expires != nil && expires.After(now.Add(maxPaymentWindow)) {
		// The hold of a later appointment in a series lasts for weeks. When this
		// attempt ends the customer can start another one.
		expires = new(now.Add(maxPaymentWindow).Truncate(time.Second))
	}
	p := &models.Payment{
		UserID: b.UserID, BookingID: &b.ID, Provider: ProviderMidtrans, OrderID: orderID, Amount: b.Price, Currency: "IDR",
		Status: models.PaymentStatusCreated, ExpiresAt: expires, LockedUntil: new(now.Add(gatewayLock)), NextCheckAt: new(now.Add(2 * time.Minute)),
	}
	if err := tx.Create(p).Error; err != nil {
		return nil, fmt.Errorf("save payment: %w", err)
	}
	if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).
		Updates(map[string]any{"payment_id": p.ID, "payment_status": models.BookingPaymentPending}).Error; err != nil {
		return nil, fmt.Errorf("link payment to booking: %w", err)
	}
	b.PaymentID, b.PaymentStatus = &p.ID, models.BookingPaymentPending
	return p, nil
}

// Lock claims the exclusive right to open the page of a payment. It fails with
// ErrInProgress while somebody else does that, and once the page is open.
func (s *Service) Lock(ctx context.Context, paymentID uint) error {
	now := s.now()
	res := s.db.WithContext(ctx).Model(&models.Payment{}).
		Where("id = ? AND status = ? AND (locked_until IS NULL OR locked_until < ?)", paymentID, models.PaymentStatusCreated, now).
		Update("locked_until", now.Add(gatewayLock))
	if res.Error != nil {
		return fmt.Errorf("lock payment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrInProgress
	}
	return nil
}

func (s *Service) unlock(ctx context.Context, paymentID uint) {
	if err := s.db.WithContext(context.WithoutCancel(ctx)).Model(&models.Payment{}).Where("id = ?", paymentID).Update("locked_until", nil).Error; err != nil {
		slog.ErrorContext(ctx, "unlock payment failed", "payment_id", paymentID, "error", err)
	}
}

// Open asks the gateway for the hosted payment page of a payment the caller
// has locked, and releases the lock. Calling it again for the same order is
// safe: the gateway replaces a page nobody used yet.
func (s *Service) Open(ctx context.Context, p *models.Payment, b *models.Booking) error {
	defer s.unlock(ctx, p.ID)
	request := CreateTransactionRequest{
		OrderID: p.OrderID, Amount: p.Amount, Description: b.ServiceName, CustomerName: b.CustomerName,
		ReturnURL: fmt.Sprintf("%s/bookings/%d/payment", s.baseURL, b.ID),
	}
	if b.User != nil {
		request.CustomerEmail = b.User.Email
	}
	if p.ExpiresAt != nil {
		// Whole minutes counted back from the end of the hold, so the
		// transaction expires at exactly the same moment.
		request.ExpiresAt = *p.ExpiresAt
		minutes := math.Ceil(p.ExpiresAt.Sub(s.now()).Minutes())
		request.StartsAt = p.ExpiresAt.Add(-time.Duration(minutes) * time.Minute)
	}
	tx, err := s.provider.CreateTransaction(ctx, request)
	if err != nil {
		slog.ErrorContext(ctx, "open payment failed", "payment_id", p.ID, "booking_id", b.ID, "error", err)
		return ErrUnavailable
	}
	res := s.db.WithContext(context.WithoutCancel(ctx)).Model(&models.Payment{}).
		Where("id = ? AND status = ?", p.ID, models.PaymentStatusCreated).
		Updates(map[string]any{"status": models.PaymentStatusPending, "snap_token": tx.Token, "redirect_url": tx.RedirectURL})
	if res.Error != nil {
		return fmt.Errorf("save payment page: %w", res.Error)
	}
	p.Status, p.SnapToken, p.RedirectURL = models.PaymentStatusPending, tx.Token, tx.RedirectURL
	return nil
}

// CancelAtGateway makes an open payment unpayable, best-effort: if a payment
// still slips through, Sync refunds it or revives the booking.
func (s *Service) CancelAtGateway(ctx context.Context, p *models.Payment) {
	if p == nil || !p.Open() || p.Status == models.PaymentStatusCreated {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.provider.CancelTransaction(ctx, p.OrderID, p.SnapToken); err != nil {
		slog.WarnContext(ctx, "cancel transaction at gateway failed", "payment_id", p.ID, "error", err)
	}
}

func lockRow[T any](tx *gorm.DB, id any) (*T, error) {
	var row T
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// LockProvider serialises everything that takes time from a provider's
// calendar and pins the booking rules it was checked against. It also finds a
// deleted provider, whose payments still have to be settled; check Bookable.
func LockProvider(tx *gorm.DB, providerID string) (*models.ServiceProvider, error) {
	var p models.ServiceProvider
	// NO KEY UPDATE does not block the foreign-key checks of unrelated inserts.
	if err := tx.Unscoped().Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&p, "id = ?", providerID).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

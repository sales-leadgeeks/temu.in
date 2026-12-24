package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/validator"
)

var (
	errWebhookBody      = apierr.Invalid("invalid webhook body")
	errWebhookSignature = apierr.New(http.StatusUnauthorized, "invalid_signature", "invalid webhook signature")
	// Midtrans retries a 503 several times; reconciliation covers the rest.
	errWebhookRetry = apierr.New(http.StatusServiceUnavailable, "try_again", "the notification could not be processed yet")
)

const maxWebhookBody = 1 << 20

type Handlers struct {
	service *Service
}

func NewHandlers(service *Service) *Handlers { return &Handlers{service: service} }

// RegisterWebhook mounts the public notification endpoint. Midtrans
// authenticates with a signature, not with a user token.
func (h *Handlers) RegisterWebhook(rg *gin.RouterGroup) {
	rg.POST("/payments/webhook", h.Webhook)
}

// RegisterAdmin mounts the refund queue on a group that already requires an
// administrator.
func (h *Handlers) RegisterAdmin(rg *gin.RouterGroup) {
	rg.GET("/refunds", h.ListRefunds)
	rg.POST("/refunds/:refundId/settle", h.SettleRefund)
	rg.POST("/refunds/:refundId/retry", h.RetryRefund)
	rg.POST("/refunds/:refundId/dismiss", h.DismissRefund)
}

// Webhook treats a notification as a hint that an order changed: after the
// signature check, the state itself is read from the gateway. transaction_status
// is not covered by the signature, so it is never trusted.
func (h *Handlers) Webhook(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBody))
	if err != nil {
		apierr.Respond(c, errWebhookBody)
		return
	}
	var n WebhookNotification
	if err := json.Unmarshal(raw, &n); err != nil {
		apierr.Respond(c, errWebhookBody)
		return
	}
	if !h.service.provider.VerifyWebhook(n) {
		apierr.Respond(c, errWebhookSignature)
		return
	}
	ctx := c.Request.Context()
	digest := sha256.Sum256(raw)
	key := hex.EncodeToString(digest[:])
	p, err := h.service.Sync(ctx, n.OrderID)
	if err != nil {
		if errors.Is(err, ErrPaymentUnknown) {
			apierr.Respond(c, err)
			return
		}
		slog.ErrorContext(ctx, "process payment notification failed", "order_id", n.OrderID, "error", err)
		apierr.Respond(c, errWebhookRetry)
		return
	}
	// The event log is for support questions. It never decides anything: a
	// repeated notification is simply settled again, which changes nothing.
	if err := h.service.recordWebhook(ctx, key, p.ID); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "received"})
}

func (s *Service) recordWebhook(ctx context.Context, key string, paymentID uint) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.PaymentWebhookEvent{EventKey: key, PaymentID: paymentID}).Error
}

// RefundDTO is a refund as an administrator sees it.
type RefundDTO struct {
	ID            uint    `json:"id"`
	BookingID     *uint   `json:"booking_id,omitempty"`
	OrderID       string  `json:"order_id"`
	PaymentType   string  `json:"payment_type"`
	CustomerName  string  `json:"customer_name"`
	CustomerEmail string  `json:"customer_email"`
	Amount        int64   `json:"amount"`
	Reason        string  `json:"reason"`
	Status        string  `json:"status"`
	Attempts      int     `json:"attempts"`
	LastError     string  `json:"last_error,omitempty"`
	Reference     string  `json:"reference,omitempty"`
	CreatedAt     string  `json:"created_at"`
	CompletedAt   *string `json:"completed_at,omitempty"`
}

func newRefundDTO(r *models.Refund) RefundDTO {
	const layout = "2006-01-02T15:04:05Z07:00"
	dto := RefundDTO{ID: r.ID, BookingID: r.BookingID, Amount: r.Amount, Reason: r.Reason, Status: r.Status, Attempts: r.Attempts,
		LastError: r.LastError, Reference: r.Reference, CreatedAt: r.CreatedAt.UTC().Format(layout)}
	if r.CompletedAt != nil {
		dto.CompletedAt = new(r.CompletedAt.UTC().Format(layout))
	}
	if r.Payment != nil {
		dto.OrderID, dto.PaymentType = r.Payment.OrderID, r.Payment.PaymentType
	}
	if r.Booking != nil {
		dto.CustomerName = r.Booking.CustomerName
		if r.Booking.User != nil {
			dto.CustomerEmail = r.Booking.User.Email
		}
	}
	return dto
}

func (h *Handlers) ListRefunds(c *gin.Context) {
	page, limit := paging.Params(c)
	status := c.Query("status")
	if status != "" && !slices.Contains(models.RefundStatuses, status) {
		apierr.Respond(c, apierr.Invalid("unknown refund status"))
		return
	}
	refunds, total, err := h.service.ListRefunds(c.Request.Context(), RefundFilter{Status: status, Page: page, Limit: limit})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]RefundDTO, 0, len(refunds))
	for i := range refunds {
		out = append(out, newRefundDTO(&refunds[i]))
	}
	c.JSON(http.StatusOK, gin.H{"refunds": out, "pagination": paging.Meta(page, limit, total)})
}

func refundID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("refundId"), 10, 32)
	if err != nil {
		apierr.Respond(c, ErrRefundNotFound)
		return 0, false
	}
	return uint(id), true
}

// recorded audits an action on a refund in the transaction that makes it.
func recorded(c *gin.Context, action, details string) func(*gorm.DB, *models.Refund) error {
	claims, _ := auth.ClaimsFromContext(c)
	return func(tx *gorm.DB, r *models.Refund) error {
		return audit.Record(tx, claims.UserID, action, "refund:"+strconv.FormatUint(uint64(r.ID), 10), details)
	}
}

type settleRequest struct {
	Reference string `json:"reference" binding:"required,not_empty,max=255"`
}

// SettleRefund records a transfer an administrator made by hand.
func (h *Handlers) SettleRefund(c *gin.Context) {
	id, ok := refundID(c)
	if !ok {
		return
	}
	var req settleRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	claims, _ := auth.ClaimsFromContext(c)
	if err := h.service.SettleRefund(c.Request.Context(), id, claims.UserID, req.Reference, recorded(c, "refund.settle", req.Reference)); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "refund settled"})
}

func (h *Handlers) RetryRefund(c *gin.Context) {
	id, ok := refundID(c)
	if !ok {
		return
	}
	if err := h.service.RetryRefund(c.Request.Context(), id, recorded(c, "refund.retry", "")); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "refund queued"})
}

type dismissRequest struct {
	Note string `json:"note" binding:"required,not_empty,max=255"`
}

// DismissRefund closes a refund that is not owed. The customer is not notified.
func (h *Handlers) DismissRefund(c *gin.Context) {
	id, ok := refundID(c)
	if !ok {
		return
	}
	var req dismissRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	claims, _ := auth.ClaimsFromContext(c)
	if err := h.service.DismissRefund(c.Request.Context(), id, claims.UserID, req.Note, recorded(c, "refund.dismiss", req.Note)); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "refund dismissed"})
}

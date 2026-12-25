package ledger

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service   *Service
	providers auth.ProviderLookup
	limits    *ratelimit.Limiter
}

func NewHandlers(service *Service, providers auth.ProviderLookup, limits *ratelimit.Limiter) *Handlers {
	return &Handlers{service: service, providers: providers, limits: limits}
}

func (h *Handlers) Register(private, admin *gin.RouterGroup) {
	private.GET("/providers/:providerId/balance", h.GetBalance)
	private.GET("/providers/:providerId/ledger", h.ListEntries)
	private.GET("/providers/:providerId/payouts", h.ListOwnPayouts)
	private.PUT("/providers/:providerId/payout-account", h.SetAccount)
	admin.GET("/balances", h.ListBalances)
	admin.GET("/payouts", h.ListPayouts)
	admin.POST("/payouts", h.CreatePayout)
	admin.POST("/payouts/:payoutId/paid", h.closePayout(models.PayoutPaid))
	admin.POST("/payouts/:payoutId/cancel", h.closePayout(models.PayoutCancelled))
	admin.POST("/payouts/:payoutId/returned", h.closePayout(models.PayoutReturned))
}

type AccountDTO struct {
	BankName      string    `json:"bank_name"`
	AccountHolder string    `json:"account_holder"`
	Last4         string    `json:"last4"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func newAccountDTO(a *models.PayoutAccount) *AccountDTO {
	if a == nil {
		return nil
	}
	return &AccountDTO{BankName: a.BankName, AccountHolder: a.AccountHolder, Last4: a.Last4, UpdatedAt: a.UpdatedAt}
}

func (h *Handlers) mine(c *gin.Context) (string, bool) {
	id := c.Param("providerId")
	return id, auth.RequireProviderAccess(c, id, h.providers)
}

func (h *Handlers) GetBalance(c *gin.Context) {
	id, ok := h.mine(c)
	if !ok {
		return
	}
	b, err := h.service.Balance(c.Request.Context(), id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	account, err := h.service.Account(c.Request.Context(), id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := gin.H{"available": b.Available, "pending": b.Pending, "fee_percent": float64(h.service.feeBPS) / 100}
	if account != nil {
		out["account"] = newAccountDTO(account)
	}
	c.JSON(http.StatusOK, out)
}

type entryBooking struct {
	ID           uint   `json:"id"`
	ServiceName  string `json:"service_name"`
	CustomerName string `json:"customer_name"`
	BookingDate  string `json:"booking_date"`
}

type entryDTO struct {
	ID        uint          `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	Kind      string        `json:"kind"`
	Amount    int64         `json:"amount"`
	Booking   *entryBooking `json:"booking,omitempty"`
	PayoutID  *uint         `json:"payout_id,omitempty"`
}

func (h *Handlers) ListEntries(c *gin.Context) {
	id, ok := h.mine(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	found, total, err := h.service.Entries(c.Request.Context(), id, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]entryDTO, 0, len(found))
	for _, e := range found {
		dto := entryDTO{ID: e.ID, CreatedAt: e.CreatedAt, Kind: e.Kind, Amount: e.Amount, PayoutID: e.PayoutID}
		if b := e.Booking; b != nil {
			dto.Booking = &entryBooking{ID: b.ID, ServiceName: b.ServiceName, CustomerName: b.CustomerName, BookingDate: b.BookingDate.Format(localtime.DateLayout)}
		}
		out = append(out, dto)
	}
	c.JSON(http.StatusOK, gin.H{"entries": out, "pagination": paging.Meta(page, limit, total)})
}

type payoutDTO struct {
	ID            uint       `json:"id"`
	CreatedAt     time.Time  `json:"created_at"`
	Amount        int64      `json:"amount"`
	Status        string     `json:"status"`
	BankName      string     `json:"bank_name"`
	AccountHolder string     `json:"account_holder"`
	Last4         string     `json:"last4"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
	Note          string     `json:"note"`
	// Only for administrators.
	ProviderID    string `json:"provider_id,omitempty"`
	BusinessName  string `json:"business_name,omitempty"`
	AccountNumber string `json:"account_number,omitempty"`
}

func newPayoutDTO(p *models.Payout) payoutDTO {
	return payoutDTO{ID: p.ID, CreatedAt: p.CreatedAt, Amount: p.Amount, Status: p.Status, BankName: p.BankName, AccountHolder: p.AccountHolder, Last4: p.Last4, ClosedAt: p.ClosedAt, Note: p.Note}
}

// forAdmin adds what is needed for the transfer. The full number shows only
// while the transfer is still to be made. One that cannot be read must not hide
// the other payouts.
func (h *Handlers) forAdmin(c *gin.Context, p *models.Payout) payoutDTO {
	out := newPayoutDTO(p)
	out.ProviderID, out.BusinessName = p.ProviderID, p.Provider.BusinessName
	if p.Status == models.PayoutPending {
		number, err := h.service.Number(p)
		if err != nil {
			slog.ErrorContext(c.Request.Context(), "the account number of a payout cannot be read", "payout_id", p.ID, "error", err)
		}
		out.AccountNumber = number
	}
	return out
}

func (h *Handlers) ListOwnPayouts(c *gin.Context) {
	id, ok := h.mine(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	found, total, err := h.service.Payouts(c.Request.Context(), PayoutFilter{ProviderID: id, Page: page, Limit: limit})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]payoutDTO, 0, len(found))
	for i := range found {
		out = append(out, newPayoutDTO(&found[i]))
	}
	c.JSON(http.StatusOK, gin.H{"payouts": out, "pagination": paging.Meta(page, limit, total)})
}

type accountRequest struct {
	BankName      string `json:"bank_name" binding:"required,not_empty,max=100"`
	AccountHolder string `json:"account_holder" binding:"required,not_empty,max=255"`
	AccountNumber string `json:"account_number" binding:"required,max=40"`
	Password      string `json:"password" binding:"required,max=1000"`
}

// SetAccount is for the owner alone; an administrator must not be able to send
// money elsewhere.
func (h *Handlers) SetAccount(c *gin.Context) {
	id, ok := h.mine(c)
	if !ok {
		return
	}
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	provider, err := h.providers.GetProvider(id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	if provider.UserID != claims.UserID {
		apierr.Respond(c, apierr.Forbidden)
		return
	}
	var req accountRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, auth.LimitPassword, strconv.FormatUint(uint64(claims.UserID), 10)) {
		return
	}
	a, err := h.service.SetAccount(c.Request.Context(), provider, req.Password, Bank{Name: strings.TrimSpace(req.BankName), Holder: strings.TrimSpace(req.AccountHolder), Number: req.AccountNumber})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"account": newAccountDTO(a)})
}

func (h *Handlers) ListBalances(c *gin.Context) {
	page, limit := paging.Params(c)
	out, total, err := h.service.Balances(c.Request.Context(), c.Query("q"), page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"balances": out, "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) ListPayouts(c *gin.Context) {
	status := c.Query("status")
	if status != "" && status != models.PayoutPending && status != models.PayoutPaid && status != models.PayoutCancelled && status != models.PayoutReturned {
		apierr.Respond(c, apierr.Invalid("unknown status"))
		return
	}
	page, limit := paging.Params(c)
	found, total, err := h.service.Payouts(c.Request.Context(), PayoutFilter{Status: status, Page: page, Limit: limit})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]payoutDTO, 0, len(found))
	for i := range found {
		out = append(out, h.forAdmin(c, &found[i]))
	}
	c.JSON(http.StatusOK, gin.H{"payouts": out, "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) respond(c *gin.Context, status int, p *models.Payout, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(status, gin.H{"payout": h.forAdmin(c, p)})
}

type createPayoutRequest struct {
	ProviderID string `json:"provider_id" binding:"required,uuid"`
	Amount     int64  `json:"amount" binding:"required,min=1"`
}

func (h *Handlers) CreatePayout(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req createPayoutRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.service.CreatePayout(c.Request.Context(), claims.UserID, req.ProviderID, req.Amount)
	h.respond(c, http.StatusCreated, p, err)
}

type closePayoutRequest struct {
	Note string `json:"note" binding:"required,not_empty,max=255"`
}

func (h *Handlers) closePayout(status string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := auth.RequireClaims(c)
		if !ok {
			return
		}
		id, err := strconv.ParseUint(c.Param("payoutId"), 10, 31)
		if err != nil {
			apierr.Respond(c, ErrPayoutNotFound)
			return
		}
		var req closePayoutRequest
		if !validator.BindAndValidate(c, &req) {
			return
		}
		p, err := h.service.ClosePayout(c.Request.Context(), claims.UserID, uint(id), status, strings.TrimSpace(req.Note))
		h.respond(c, http.StatusOK, p, err)
	}
}

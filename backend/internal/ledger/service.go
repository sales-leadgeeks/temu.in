package ledger

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/secretbox"
)

var (
	ErrNoAccount = apierr.New(http.StatusConflict, "no_payout_account", "the business has not entered a bank account")
	// ErrUnreadableAccount: the encryption key changed and the old one is gone.
	ErrUnreadableAccount = apierr.New(http.StatusConflict, "payout_account_unreadable", "the bank account cannot be read any more; the business has to enter it again")
	ErrBalance           = apierr.New(http.StatusConflict, "payout_exceeds_balance", "the amount is more than can be paid out")
	ErrPayoutNotFound    = apierr.New(http.StatusNotFound, "payout_not_found", "payout not found")
	ErrPayoutClosed      = apierr.New(http.StatusConflict, "payout_closed", "this payout is finished already")
	ErrAccountNumber     = apierr.New(http.StatusBadRequest, "invalid_account_number", "an account number has 6 to 20 digits")
)

// Service shows the books and pays businesses out.
type Service struct {
	db     *gorm.DB
	box    *secretbox.Box
	outbox *notification.Outbox
	feeBPS int
	now    func() time.Time
}

func NewService(db *gorm.DB, box *secretbox.Box, outbox *notification.Outbox, l *Ledger) *Service {
	return &Service{db: db, box: box, outbox: outbox, feeBPS: l.FeeBPS, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func purpose(providerID string) string { return "bank-account:" + providerID }

func (s *Service) Balance(ctx context.Context, providerID string) (Balance, error) {
	return balance(s.db.WithContext(ctx), providerID)
}

// Account returns the bank account of a business, or nil.
func (s *Service) Account(ctx context.Context, providerID string) (*models.PayoutAccount, error) {
	var a models.PayoutAccount
	err := s.db.WithContext(ctx).First(&a, "provider_id = ?", providerID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &a, err
}

// Bank is where a business wants its money.
type Bank struct{ Name, Holder, Number string }

// digits strips what people type between the digits of an account number, and
// returns "" when something else is in it.
func digits(raw string) string {
	out := strings.NewReplacer(" ", "", "-", "", ".", "").Replace(raw)
	if len(out) < 6 || len(out) > 20 || strings.Trim(out, "0123456789") != "" {
		return ""
	}
	return out
}

// SetAccount changes where payouts go. It asks for the owner's password and
// tells them by email: this is what somebody in a stolen session would change.
func (s *Service) SetAccount(ctx context.Context, provider *models.ServiceProvider, password string, in Bank) (*models.PayoutAccount, error) {
	number := digits(in.Number)
	if number == "" {
		return nil, ErrAccountNumber
	}
	row := &models.PayoutAccount{ProviderID: provider.ID, BankName: in.Name, AccountHolder: in.Holder, AccountNumber: s.box.Seal([]byte(number), purpose(provider.ID)), Last4: number[len(number)-4:], UpdatedAt: s.now()}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner models.User
		if err := tx.First(&owner, provider.UserID).Error; err != nil {
			return fmt.Errorf("load owner: %w", err)
		}
		if err := auth.VerifyPassword(&owner, password); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(row).Error; err != nil {
			return fmt.Errorf("save bank account: %w", err)
		}
		return s.outbox.SecurityChanged(tx, &owner, models.SecurityBankAccount, s.now())
	})
	return row, err
}

// Entries lists the books of a business, the latest first.
func (s *Service) Entries(ctx context.Context, providerID string, page, limit int) ([]models.LedgerEntry, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.LedgerEntry{}).Where("provider_id = ?", providerID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count ledger entries: %w", err)
	}
	var out []models.LedgerEntry
	err := q.Preload("Booking").Order("id DESC").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, err
}

// PayoutFilter selects payouts.
type PayoutFilter struct {
	ProviderID, Status string
	Page, Limit        int
}

func (s *Service) Payouts(ctx context.Context, f PayoutFilter) ([]models.Payout, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Payout{})
	if f.ProviderID != "" {
		q = q.Where("provider_id = ?", f.ProviderID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count payouts: %w", err)
	}
	var out []models.Payout
	err := q.Preload("Provider", models.WithDeleted).Order("id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&out).Error
	return out, total, err
}

// Number is the full account number of a payout, for the administrator who makes
// the transfer. It is empty once the business has left.
func (s *Service) Number(p *models.Payout) (string, error) {
	if len(p.AccountNumber) == 0 {
		return "", nil
	}
	number, err := s.box.Open(p.AccountNumber, purpose(p.ProviderID))
	return string(number), err
}

// ProviderBalance is a business in the administrator's list.
type ProviderBalance struct {
	ProviderID   string `json:"provider_id"`
	BusinessName string `json:"business_name"`
	Balance
	// AccountChangedAt is when the bank account was last changed; nil without one.
	AccountChangedAt *time.Time `json:"account_changed_at,omitempty"`
}

// Balances lists businesses with money to come, the largest first. query is part
// of a name.
func (s *Service) Balances(ctx context.Context, query string, page, limit int) ([]ProviderBalance, int64, error) {
	db := s.db.WithContext(ctx)
	args := map[string]any{"limit": limit, "offset": (page - 1) * limit, "term": database.Contains(query)}
	const from = `FROM (SELECT e.provider_id, COALESCE(SUM(e.amount) FILTER (WHERE ` + settled + `), 0)::bigint AS available, COALESCE(SUM(e.amount) FILTER (WHERE NOT ` + settled + `), 0)::bigint AS pending
			FROM ledger_entries e LEFT JOIN bookings b ON b.id = e.booking_id GROUP BY e.provider_id) t JOIN service_providers p ON p.id = t.provider_id
		WHERE (available <> 0 OR pending <> 0) AND p.business_name ILIKE @term`
	var total int64
	if err := db.Raw(`SELECT COUNT(*) `+from, args).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count balances: %w", err)
	}
	out := []ProviderBalance{}
	err := db.Raw(`SELECT t.*, p.business_name, (SELECT a.updated_at FROM payout_accounts a WHERE a.provider_id = p.id) AS account_changed_at `+from+`
		ORDER BY available DESC, t.provider_id LIMIT @limit OFFSET @offset`, args).Scan(&out).Error
	return out, total, err
}

// CreatePayout sets money aside for a transfer. The lock on the business makes
// sure that nothing is paid out twice.
func (s *Service) CreatePayout(ctx context.Context, adminID uint, providerID string, amount int64) (*models.Payout, error) {
	var out *models.Payout
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var provider models.ServiceProvider
		err := tx.Unscoped().Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&provider, "id = ?", providerID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return auth.ErrProviderNotFound
		}
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var account models.PayoutAccount
		err = tx.First(&account, "provider_id = ?", providerID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNoAccount
		}
		if err != nil {
			return fmt.Errorf("load bank account: %w", err)
		}
		number, err := s.box.Open(account.AccountNumber, purpose(providerID))
		if err != nil {
			return ErrUnreadableAccount
		}
		account.AccountNumber = s.box.Seal(number, purpose(providerID))
		b, err := balance(tx, providerID)
		if err != nil {
			return err
		}
		if amount > b.Available {
			return ErrBalance.WithDetails(b)
		}
		out = &models.Payout{CreatedAt: s.now(), ProviderID: providerID, Provider: provider, Amount: amount, Status: models.PayoutPending, BankName: account.BankName,
			AccountHolder: account.AccountHolder, AccountNumber: account.AccountNumber, Last4: account.Last4, CreatedBy: &adminID}
		if err := tx.Omit(clause.Associations).Create(out).Error; err != nil {
			return fmt.Errorf("save payout: %w", err)
		}
		if err := s.entry(tx, out, -amount); err != nil {
			return err
		}
		return audit.Record(tx, adminID, "payout.create", fmt.Sprintf("payout:%d", out.ID), "")
	})
	return out, err
}

func (s *Service) entry(tx *gorm.DB, p *models.Payout, amount int64) error {
	if err := tx.Create(&models.LedgerEntry{CreatedAt: s.now(), ProviderID: p.ProviderID, PayoutID: &p.ID, Kind: models.LedgerPayout, Amount: amount}).Error; err != nil {
		return fmt.Errorf("write ledger entry: %w", err)
	}
	return nil
}

// from is the state a payout has to be in for a change.
var from = map[string]string{models.PayoutPaid: models.PayoutPending, models.PayoutCancelled: models.PayoutPending, models.PayoutReturned: models.PayoutPaid}

// ClosePayout records that the money was transferred, with the bank's reference;
// that it will not be, with the reason; or that the bank sent it back. In the last
// two cases the amount goes back to the balance.
func (s *Service) ClosePayout(ctx context.Context, adminID, id uint, status, note string) (*models.Payout, error) {
	var out models.Payout
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&out, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPayoutNotFound
		}
		if err != nil {
			return fmt.Errorf("lock payout: %w", err)
		}
		if out.Status != from[status] {
			return ErrPayoutClosed
		}
		if status == models.PayoutReturned {
			note = out.Note + "; " + note // the reference stays findable
		}
		out.Status, out.Note, out.ClosedBy, out.ClosedAt = status, note, &adminID, new(s.now())
		if err := tx.Model(&out).Select("status", "note", "closed_by", "closed_at").Updates(&out).Error; err != nil {
			return fmt.Errorf("close payout: %w", err)
		}
		if err := tx.Unscoped().Preload("User").First(&out.Provider, "id = ?", out.ProviderID).Error; err != nil {
			return fmt.Errorf("load provider: %w", err)
		}
		if status != models.PayoutPaid {
			if err := s.entry(tx, &out, out.Amount); err != nil {
				return err
			}
		}
		if status != models.PayoutCancelled { // the business never heard of a cancelled one
			if err := s.outbox.PayoutClosed(tx, &out); err != nil {
				return err
			}
		}
		return audit.Record(tx, adminID, "payout."+status, fmt.Sprintf("payout:%d", id), note)
	})
	return &out, err
}

// Owed reports whether the books of a business are still open: money to come, a
// debt, or a transfer that is not finished.
func Owed(tx *gorm.DB, providerIDs []string) (bool, error) {
	var total struct {
		Balance int64
		Open    int64
	}
	err := tx.Raw(`SELECT (SELECT COALESCE(SUM(amount), 0) FROM ledger_entries WHERE provider_id IN @ids) AS balance,
		(SELECT COUNT(*) FROM payouts WHERE provider_id IN @ids AND status = 'pending') AS open`, map[string]any{"ids": providerIDs}).Scan(&total).Error
	if err != nil {
		return false, fmt.Errorf("sum balance: %w", err)
	}
	return total.Balance != 0 || total.Open > 0, nil
}

// Reseal writes bank accounts that an earlier key encrypted with the current one,
// so that the earlier key can be thrown away.
func (s *Service) Reseal(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	var accounts []models.PayoutAccount
	var payouts []models.Payout
	if err := errors.Join(db.Find(&accounts).Error, db.Where("account_number IS NOT NULL").Find(&payouts).Error); err != nil {
		return fmt.Errorf("load bank accounts: %w", err)
	}
	var errs error
	reseal := func(table, key string, id any, providerID string, sealed []byte) {
		fresh, changed, err := s.box.Reseal(sealed, purpose(providerID))
		if err == nil && changed {
			// Only if nobody has changed it in the meantime.
			err = db.Exec("UPDATE "+table+" SET account_number = ? WHERE "+key+" = ? AND account_number = ?", fresh, id, sealed).Error
		}
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("%s %v: %w", table, id, err))
		}
	}
	for _, a := range accounts {
		reseal("payout_accounts", "provider_id", a.ProviderID, a.ProviderID, a.AccountNumber)
	}
	for _, p := range payouts {
		reseal("payouts", "id", p.ID, p.ProviderID, p.AccountNumber)
	}
	return errs
}

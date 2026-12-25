// Package admin holds what only administrators do: managing accounts,
// deciding about providers and looking after the platform. Every change is
// recorded in the audit log, in the same transaction.
package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

var (
	ErrUserNotFound     = apierr.New(http.StatusNotFound, "user_not_found", "user not found")
	ErrOwnAccount       = apierr.New(http.StatusConflict, "own_account", "you cannot do this to your own account")
	ErrAlreadySuspended = apierr.New(http.StatusConflict, "already_suspended", "this account is already suspended")
	ErrNotSuspended     = apierr.New(http.StatusConflict, "not_suspended", "this account is not suspended")
)

type Service struct {
	db       *gorm.DB
	accounts *auth.Service
	outbox   *notification.Outbox
	now      func() time.Time
}

func NewService(db *gorm.DB, accounts *auth.Service, outbox *notification.Outbox) *Service {
	return &Service{db: db, accounts: accounts, outbox: outbox, now: time.Now}
}

func like(term string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(term)) + "%"
}

// page counts q and loads one page of it.
func page[T any](q *gorm.DB, order string, page, limit int) ([]T, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count: %w", err)
	}
	var out []T
	if err := q.Order(order).Offset((page - 1) * limit).Limit(limit).Find(&out).Error; err != nil {
		return nil, 0, fmt.Errorf("list: %w", err)
	}
	return out, total, nil
}

type UserFilter struct {
	Query, Role string
	Suspended   *bool
	Page, Limit int
}

func (s *Service) Users(ctx context.Context, f UserFilter) ([]models.User, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.User{}).Omit("password")
	if f.Query != "" {
		q = q.Where("email ILIKE ? OR name ILIKE ?", like(f.Query), like(f.Query))
	}
	if f.Role != "" {
		q = q.Where("role = ?", f.Role)
	}
	if f.Suspended != nil {
		if *f.Suspended {
			q = q.Where("suspended_at IS NOT NULL")
		} else {
			q = q.Where("suspended_at IS NULL")
		}
	}
	return page[models.User](q, "id DESC", f.Page, f.Limit)
}

func (s *Service) User(ctx context.Context, id uint) (*models.User, error) {
	var u models.User
	err := s.db.WithContext(ctx).Omit("password").First(&u, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrUserNotFound
	}
	return &u, err
}

// change locks an account that is not the caller's own, applies f and returns
// the result. Because nobody can demote or suspend themselves, at least one
// administrator always remains.
func (s *Service) change(ctx context.Context, actorID, id uint, action, details string, f func(tx *gorm.DB, u *models.User) error) (*models.User, error) {
	if actorID == id {
		return nil, ErrOwnAccount
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Two administrators acting on each other queue here; the second one
		// then finds that it is no longer an administrator. The weaker lock does
		// not collide with rows that merely refer to an account.
		var pair []models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Order("id").Find(&pair, "id IN ?", []uint{actorID, id}).Error; err != nil {
			return fmt.Errorf("lock accounts: %w", err)
		}
		var target *models.User
		for i := range pair {
			if pair[i].ID == actorID && (pair[i].Role != models.RoleAdmin || pair[i].SuspendedAt != nil) {
				return apierr.Forbidden
			}
			if pair[i].ID == id {
				target = &pair[i]
			}
		}
		if target == nil {
			return ErrUserNotFound
		}
		if err := f(tx, target); err != nil {
			return err
		}
		return audit.Record(tx, actorID, action, "user:"+strconv.FormatUint(uint64(id), 10), details)
	})
	if err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

func (s *Service) SetRole(ctx context.Context, actorID, id uint, role string) (*models.User, error) {
	return s.change(ctx, actorID, id, "user.role", role, func(tx *gorm.DB, u *models.User) error {
		return tx.Model(u).Update("role", role).Error
	})
}

// ResetTwoFactor helps somebody who lost their device and their recovery codes.
// They must have proved who they are in another way; the audit log says who
// decided that.
func (s *Service) ResetTwoFactor(ctx context.Context, actorID, id uint) (*models.User, error) {
	return s.change(ctx, actorID, id, "user.reset_two_factor", "", func(tx *gorm.DB, u *models.User) error {
		return s.accounts.RemoveTwoFactor(tx, u)
	})
}

// Suspend signs an account out everywhere and keeps it out. A business it owns
// goes offline too, because nobody could answer its customers.
func (s *Service) Suspend(ctx context.Context, actorID, id uint, reason string) (*models.User, error) {
	return s.change(ctx, actorID, id, "user.suspend", reason, func(tx *gorm.DB, u *models.User) error {
		if u.SuspendedAt != nil {
			return ErrAlreadySuspended
		}
		now := s.now()
		if err := tx.Model(u).Updates(map[string]any{"suspended_at": now, "suspension_reason": reason}).Error; err != nil {
			return err
		}
		if err := s.accounts.RevokeAll(tx, id, auth.RevokedSuspended, ""); err != nil {
			return err
		}
		if err := tx.Model(&models.ServiceProvider{}).Where("user_id = ? AND status = ?", id, models.ProviderApproved).
			Updates(map[string]any{"status": models.ProviderSuspended, "status_reason": reason, "reviewed_by": actorID, "reviewed_at": now}).Error; err != nil {
			return fmt.Errorf("suspend provider: %w", err)
		}
		return s.outbox.AccountSuspended(tx, u, reason, now)
	})
}

// Restore lets an account back in. Its business stays offline until it is
// restored on its own.
func (s *Service) Restore(ctx context.Context, actorID, id uint) (*models.User, error) {
	return s.change(ctx, actorID, id, "user.restore", "", func(tx *gorm.DB, u *models.User) error {
		if u.SuspendedAt == nil {
			return ErrNotSuspended
		}
		if err := tx.Model(u).Updates(map[string]any{"suspended_at": nil, "suspension_reason": ""}).Error; err != nil {
			return err
		}
		return s.outbox.AccountRestored(tx, u, s.now())
	})
}

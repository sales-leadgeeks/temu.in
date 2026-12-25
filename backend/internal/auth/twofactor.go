package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/secretbox"
)

var (
	// ErrTwoFactorRequired tells the sign-in form to ask for a code.
	ErrTwoFactorRequired = apierr.New(http.StatusUnauthorized, "two_factor_required", "enter the code of your authenticator app")
	ErrTwoFactorInvalid  = apierr.New(http.StatusForbidden, "two_factor_invalid", "the code is wrong or was used already")
	// ErrTwoFactorSetup keeps administrators out until they have a second factor.
	ErrTwoFactorSetup   = apierr.New(http.StatusForbidden, "two_factor_setup_required", "administrators need two-factor authentication")
	ErrTwoFactorOn      = apierr.New(http.StatusConflict, "two_factor_on", "two-factor authentication is on already")
	ErrTwoFactorOff     = apierr.New(http.StatusConflict, "two_factor_off", "two-factor authentication is not on")
	ErrTwoFactorNoSetup = apierr.New(http.StatusConflict, "two_factor_not_started", "start the setup first")
	ErrWrongPassword    = apierr.New(http.StatusForbidden, "wrong_password", "the current password is wrong")
	ErrNoPassword       = apierr.New(http.StatusConflict, "no_password", "this account has no password yet")
	ErrTooManyCodes     = apierr.New(http.StatusTooManyRequests, "rate_limited", "too many wrong codes, try again later")
)

const recoveryCodeCount = 10

// VerifyPassword checks a password somebody types again before a sensitive
// change.
func VerifyPassword(u *models.User, password string) error {
	if u.Password == "" {
		return ErrNoPassword
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(password)) != nil {
		return ErrWrongPassword
	}
	return nil
}

func purpose(userID uint) string { return fmt.Sprintf("two-factor:%d", userID) }

// TwoFactorSetup is what an authenticator app needs to know.
type TwoFactorSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// account loads and locks the caller's account and checks the password.
func (s *Service) account(tx *gorm.DB, userID uint, password string) (*models.User, error) {
	var u models.User
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, userID).Error; err != nil {
		return nil, fmt.Errorf("load account: %w", err)
	}
	return &u, VerifyPassword(&u, password)
}

// BeginTwoFactor creates a secret. Nothing changes until ConfirmTwoFactor proves
// that the app works. The password is asked for because somebody else at an
// unlocked phone could lock the owner out this way.
func (s *Service) BeginTwoFactor(ctx context.Context, userID uint, password string) (*TwoFactorSetup, error) {
	var out *TwoFactorSetup
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.account(tx, userID, password)
		if err != nil {
			return err
		}
		if u.TwoFactorAt != nil {
			return ErrTwoFactorOn
		}
		secret := secretbox.Random(20)
		row := models.TwoFactorSecret{UserID: userID, Secret: s.cfg.Box.Seal(secret, purpose(userID)), CreatedAt: s.now()}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return fmt.Errorf("save two-factor secret: %w", err)
		}
		out = &TwoFactorSetup{Secret: base32NoPad.EncodeToString(secret), URI: totpURI(secret, u.Email)}
		return nil
	})
	return out, err
}

// ConfirmTwoFactor switches the second factor on and returns the recovery codes.
// Other devices are signed out: they never showed a code.
func (s *Service) ConfirmTwoFactor(ctx context.Context, userID uint, sessionID, code string) ([]string, error) {
	var codes []string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, userID).Error; err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		if u.TwoFactorAt != nil {
			return ErrTwoFactorOn
		}
		ok, err := s.checkTOTP(tx, userID, normalizeCode(code))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTwoFactorNoSetup
		}
		if err != nil {
			return err
		}
		if !ok {
			return ErrTwoFactorInvalid
		}
		if codes, err = newRecoveryCodes(tx, userID); err != nil {
			return err
		}
		if err := tx.Model(&u).Update("two_factor_at", s.now()).Error; err != nil {
			return fmt.Errorf("switch two-factor on: %w", err)
		}
		if err := s.RevokeAll(tx, userID, RevokedTwoFactor, sessionID); err != nil {
			return err
		}
		return s.outbox.SecurityChanged(tx, &u, models.SecurityTwoFactorOn, s.now())
	})
	return codes, err
}

// RenewRecoveryCodes replaces all recovery codes.
func (s *Service) RenewRecoveryCodes(ctx context.Context, userID uint, password, code string) ([]string, error) {
	var codes []string
	err := s.withSecondFactor(ctx, userID, password, code, func(tx *gorm.DB, _ *models.User) (err error) {
		codes, err = newRecoveryCodes(tx, userID)
		return err
	})
	return codes, err
}

func (s *Service) DisableTwoFactor(ctx context.Context, userID uint, password, code string) error {
	return s.withSecondFactor(ctx, userID, password, code, func(tx *gorm.DB, u *models.User) error {
		return s.RemoveTwoFactor(tx, u)
	})
}

// RemoveTwoFactor switches the second factor off without a code, inside the
// caller's transaction. Administrators do this for people who lost everything.
func (s *Service) RemoveTwoFactor(tx *gorm.DB, u *models.User) error {
	if u.TwoFactorAt == nil {
		return ErrTwoFactorOff
	}
	if err := s.dropTwoFactor(tx, u); err != nil {
		return err
	}
	return s.outbox.SecurityChanged(tx, u, models.SecurityTwoFactorOff, s.now())
}

func (s *Service) dropTwoFactor(tx *gorm.DB, u *models.User) error {
	if err := errors.Join(
		tx.Model(u).Update("two_factor_at", nil).Error,
		tx.Delete(&models.TwoFactorSecret{}, "user_id = ?", u.ID).Error,
		tx.Delete(&models.RecoveryCode{}, "user_id = ?", u.ID).Error,
	); err != nil {
		return fmt.Errorf("switch two-factor off: %w", err)
	}
	return nil
}

func (s *Service) withSecondFactor(ctx context.Context, userID uint, password, code string, f func(*gorm.DB, *models.User) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.account(tx, userID, password)
		if err != nil {
			return err
		}
		if u.TwoFactorAt == nil {
			return ErrTwoFactorOff
		}
		if err := s.checkSecondFactor(tx, u, code); err != nil {
			return err
		}
		return f(tx, u)
	})
}

// RecoveryCodesLeft tells how many unused codes an account has.
func (s *Service) RecoveryCodesLeft(ctx context.Context, userID uint) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&models.RecoveryCode{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// checkSecondFactor accepts a code of the app or a recovery code and uses it up.
func (s *Service) checkSecondFactor(tx *gorm.DB, u *models.User, code string) error {
	code = normalizeCode(code)
	if len(code) == 6 {
		ok, err := s.checkTOTP(tx, u.ID, code)
		if err != nil {
			return err
		}
		if !ok {
			return ErrTwoFactorInvalid
		}
		return nil
	}
	res := tx.Delete(&models.RecoveryCode{}, "user_id = ? AND code_hash = ?", u.ID, HashSecret(code))
	if res.Error != nil {
		return fmt.Errorf("use recovery code: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrTwoFactorInvalid
	}
	return s.outbox.SecurityChanged(tx, u, models.SecurityRecoveryCodeUsed, s.now())
}

// checkTOTP verifies a code against the stored secret. The row lock makes sure
// that two requests cannot both use it.
func (s *Service) checkTOTP(tx *gorm.DB, userID uint, code string) (bool, error) {
	var row models.TwoFactorSecret
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "user_id = ?", userID).Error; err != nil {
		return false, fmt.Errorf("load two-factor secret: %w", err)
	}
	secret, err := s.cfg.Box.Open(row.Secret, purpose(userID))
	if err != nil {
		return false, err
	}
	step, ok := matchTOTP(secret, code, s.now(), row.LastStep)
	if !ok {
		return false, nil
	}
	// Written with the current key, so an old one can be retired.
	if err := tx.Model(&row).Updates(map[string]any{"last_step": step, "secret": s.cfg.Box.Seal(secret, purpose(userID))}).Error; err != nil {
		return false, fmt.Errorf("use code: %w", err)
	}
	return true, nil
}

// normalizeCode accepts the spaces and dashes people type.
func normalizeCode(code string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, code))
}

// newRecoveryCodes replaces the codes of an account. 80 random bits each, so a
// plain hash is enough.
func newRecoveryCodes(tx *gorm.DB, userID uint) ([]string, error) {
	if err := tx.Delete(&models.RecoveryCode{}, "user_id = ?", userID).Error; err != nil {
		return nil, fmt.Errorf("drop recovery codes: %w", err)
	}
	codes, rows := make([]string, recoveryCodeCount), make([]models.RecoveryCode, recoveryCodeCount)
	for i := range codes {
		raw := base32NoPad.EncodeToString(secretbox.Random(10))
		codes[i] = raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:]
		rows[i] = models.RecoveryCode{UserID: userID, CodeHash: HashSecret(raw)}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return nil, fmt.Errorf("save recovery codes: %w", err)
	}
	return codes, nil
}

// Sessions lists the devices an account is signed in on, the latest first.
func (s *Service) Sessions(ctx context.Context, userID uint) ([]models.Session, error) {
	var out []models.Session
	err := s.db.WithContext(ctx).Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, s.now()).Order("last_used_at DESC").Limit(100).Find(&out).Error
	return out, err
}

// EndSession signs one device of an account out.
func (s *Service) EndSession(ctx context.Context, userID uint, id string) error {
	res := s.db.WithContext(ctx).Model(&models.Session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, userID).
		Updates(map[string]any{"revoked_at": s.now(), "revoked_reason": RevokedByUser})
	if res.Error != nil {
		return fmt.Errorf("end session: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// EndOtherSessions signs every other device out and revokes calendar addresses.
func (s *Service) EndOtherSessions(ctx context.Context, userID uint, current string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return s.RevokeAll(tx, userID, RevokedByUser, current) })
}

var ErrSessionNotFound = apierr.New(http.StatusNotFound, "session_not_found", "this device is not signed in")

// SessionDTO is one device in the list.
type SessionDTO struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	Current    bool      `json:"current"`
}

// Reseal writes the secrets of authenticator apps that an earlier key encrypted
// with the current one, so that the earlier key can be thrown away.
func (s *Service) Reseal(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	var rows []models.TwoFactorSecret
	if err := db.Find(&rows).Error; err != nil {
		return fmt.Errorf("load two-factor secrets: %w", err)
	}
	var errs error
	for _, row := range rows {
		fresh, changed, err := s.cfg.Box.Reseal(row.Secret, purpose(row.UserID))
		if err == nil && changed {
			err = db.Model(&models.TwoFactorSecret{}).Where("user_id = ? AND secret = ?", row.UserID, row.Secret).Update("secret", fresh).Error
		}
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("two-factor secret of user %d: %w", row.UserID, err))
		}
	}
	return errs
}

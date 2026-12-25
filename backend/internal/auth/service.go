package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/secretbox"
)

var (
	ErrTokenInvalid   = apierr.New(http.StatusBadRequest, "token_invalid", "this link is invalid or has expired")
	ErrEmailTaken     = apierr.New(http.StatusConflict, "email_taken", "an account with this email already exists")
	ErrBadCredentials = apierr.New(http.StatusUnauthorized, "bad_credentials", "wrong email or password")
	ErrSuspended      = apierr.New(http.StatusForbidden, "account_suspended", "this account is suspended")
	ErrSessionInvalid = apierr.New(http.StatusUnauthorized, "session_invalid", "the session has ended, sign in again")
	ErrVerified       = apierr.New(http.StatusConflict, "already_verified", "the email is already verified")
)

const (
	resetTokenLife  = time.Hour
	verifyTokenLife = 24 * time.Hour
	// refreshGrace lets two tabs refresh with the same token at once. Using a
	// rotated token later than this is treated as theft.
	refreshGrace = 20 * time.Second
	// sessionHistory is how long ended sessions are kept.
	sessionHistory = 30 * 24 * time.Hour
	// messageHistory is how long sent messages stay in the notification centre.
	messageHistory = 365 * 24 * time.Hour
)

// Reasons a session was ended.
const (
	RevokedLogout    = "logout"
	RevokedReuse     = "token_reuse"
	RevokedPassword  = "password_changed"
	RevokedSuspended = "suspended"
	RevokedByUser    = "revoked_by_user"
	RevokedTwoFactor = "two_factor"
)

type Config struct {
	Secret     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	// Box encrypts the secrets of authenticator apps.
	Box *secretbox.Box
	// AdminTwoFactor: an administrator without a second factor has only the
	// rights of an ordinary user.
	AdminTwoFactor bool
	// Google is nil when signing in with Google is off.
	Google *GoogleConfig
}

// Service owns accounts' credentials and sessions.
type Service struct {
	db     *gorm.DB
	outbox *notification.Outbox
	cfg    Config
	now    func() time.Time
}

func NewService(db *gorm.DB, outbox *notification.Outbox, cfg Config) *Service {
	if cfg.AccessTTL <= 0 {
		cfg.AccessTTL = 15 * time.Minute
	}
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 7 * 24 * time.Hour
	}
	if cfg.Box == nil {
		cfg.Box, _ = secretbox.New(cfg.Secret + " two-factor") // tests and development
	}
	return &Service{db: db, outbox: outbox, cfg: cfg, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Device describes where a request comes from, for the list of sessions.
type Device struct{ IP, UserAgent string }

// Tokens are handed to a client after signing in or refreshing.
type Tokens struct {
	Access         string
	Refresh        string
	RefreshExpires time.Time
	User           *models.User
	HasProvider    bool
}

type Registration struct {
	Email, Password, Name, Locale string
}

// Register creates an account, sends the verification email and signs in.
func (s *Service) Register(ctx context.Context, in Registration, device Device) (*Tokens, error) {
	email := models.NormalizeEmail(in.Email)
	if err := CheckPassword(in.Password, email); err != nil {
		return nil, err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	var out *Tokens
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		user := &models.User{Email: email, Password: hash, Name: in.Name, Role: models.RoleUser, Locale: in.Locale}
		res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "email"}}, DoNothing: true}).Create(user)
		if res.Error != nil {
			return fmt.Errorf("save account: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrEmailTaken
		}
		if err := s.sendVerification(tx, user); err != nil {
			return err
		}
		out, err = s.startSession(tx, user, device)
		return err
	})
	return out, err
}

// Credentials are what somebody signs in with.
type Credentials struct {
	Email, Password string
	// Code is the second factor, if the account has one.
	Code string
	// MayTryCode limits guesses of the code. It is asked only once the password
	// is right, so strangers cannot use the limit up. Nil means no limit.
	MayTryCode func(userID uint) bool
}

// Login checks the credentials and starts a session.
func (s *Service) Login(ctx context.Context, in Credentials, device Device) (*Tokens, error) {
	email, password := in.Email, in.Password
	db := s.db.WithContext(ctx)
	var user models.User
	err := db.First(&user, "email = ?", models.NormalizeEmail(email)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return nil, ErrBadCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("load account: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		return nil, ErrBadCredentials
	}
	// Only somebody who knows the password learns about a suspension.
	if user.SuspendedAt != nil {
		return nil, ErrSuspended
	}
	if cost, err := bcrypt.Cost([]byte(user.Password)); err == nil && cost < HashCost && len(password) <= maxPasswordBytes {
		if hash, err := HashPassword(password); err == nil {
			if err := db.Model(&user).Update("password", hash).Error; err != nil {
				slog.WarnContext(ctx, "upgrade password hash failed", "user_id", user.ID, "error", err)
			}
		}
	}
	if user.TwoFactorAt == nil {
		return s.StartSession(ctx, &user, device)
	}
	return s.secondFactor(ctx, &user, in.Code, in.MayTryCode, device)
}

// secondFactor starts a session once the code is right as well.
func (s *Service) secondFactor(ctx context.Context, user *models.User, code string, may func(uint) bool, device Device) (*Tokens, error) {
	if code == "" {
		return nil, ErrTwoFactorRequired
	}
	if may != nil && !may(user.ID) {
		return nil, ErrTooManyCodes
	}
	var out *Tokens
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := unchanged(tx, user); err != nil {
			return err
		}
		if err := s.checkSecondFactor(tx, user, code); err != nil {
			return err
		}
		var err error
		out, err = s.startSession(tx, user, device)
		return err
	})
	return out, err
}

// StartSession signs a user in without a password check. The caller has
// already established who they are.
func (s *Service) StartSession(ctx context.Context, user *models.User, device Device) (*Tokens, error) {
	var out *Tokens
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := unchanged(tx, user); err != nil {
			return err
		}
		var err error
		out, err = s.startSession(tx, user, device)
		return err
	})
	return out, err
}

// unchanged makes sure that what a sign-in has checked still holds. Checking a
// password takes a while; a reset, a suspension or a new second factor in the
// meantime has ended all sessions already and would miss this one. The lock
// makes later changes wait until the session exists.
func unchanged(tx *gorm.DB, checked *models.User) error {
	var now models.User
	if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&now, checked.ID).Error; err != nil {
		return fmt.Errorf("check account again: %w", err)
	}
	if now.SuspendedAt != nil {
		return ErrSuspended
	}
	if now.Password != checked.Password || (now.TwoFactorAt == nil) != (checked.TwoFactorAt == nil) {
		return ErrSessionInvalid
	}
	return nil
}

func (s *Service) startSession(tx *gorm.DB, user *models.User, device Device) (*Tokens, error) {
	now := s.now()
	session := &models.Session{UserID: user.ID, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(s.cfg.RefreshTTL), UserAgent: cut(device.UserAgent, 255), IP: cut(device.IP, 64)}
	if err := tx.Create(session).Error; err != nil {
		return nil, fmt.Errorf("save session: %w", err)
	}
	return s.issue(tx, user, session)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *Service) issue(tx *gorm.DB, user *models.User, session *models.Session) (*Tokens, error) {
	raw, hash, err := NewSecret()
	if err != nil {
		return nil, err
	}
	if err := tx.Create(&models.RefreshToken{TokenHash: hash, SessionID: session.ID, CreatedAt: s.now()}).Error; err != nil {
		return nil, fmt.Errorf("save refresh token: %w", err)
	}
	access, err := signAccessToken([]byte(s.cfg.Secret), user.ID, session.ID, s.now(), s.cfg.AccessTTL)
	if err != nil {
		return nil, fmt.Errorf("sign access token: %w", err)
	}
	owns, err := HasProvider(tx, user.ID)
	if err != nil {
		return nil, err
	}
	return &Tokens{Access: access, Refresh: raw, RefreshExpires: session.ExpiresAt, User: user, HasProvider: owns}, nil
}

// HasProvider reports whether an account owns a business.
func HasProvider(tx *gorm.DB, userID uint) (bool, error) {
	var n int64
	if err := tx.Model(&models.ServiceProvider{}).Where("user_id = ?", userID).Count(&n).Error; err != nil {
		return false, fmt.Errorf("look for a provider: %w", err)
	}
	return n > 0, nil
}

// Refresh exchanges a refresh token for a new pair. A token that was exchanged
// before can only be a copy, so its whole session ends, except within a short
// grace period in which another tab may simply have been a moment slower.
func (s *Service) Refresh(ctx context.Context, raw string, device Device) (*Tokens, error) {
	var out *Tokens
	reused := ""
	hash := HashSecret(raw)
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sessionID string
		if err := tx.Model(&models.RefreshToken{}).Where("token_hash = ?", hash).Pluck("session_id", &sessionID).Error; err != nil {
			return fmt.Errorf("find refresh token: %w", err)
		}
		if sessionID == "" {
			return ErrSessionInvalid
		}
		// The session row serialises concurrent refreshes of one family.
		var session models.Session
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&session, "id = ?", sessionID).Error; err != nil {
			return fmt.Errorf("lock session: %w", err)
		}
		var token models.RefreshToken
		if err := tx.First(&token, "token_hash = ?", hash).Error; err != nil {
			return fmt.Errorf("load refresh token: %w", err)
		}
		now := s.now()
		if session.RevokedAt != nil || !session.ExpiresAt.After(now) {
			return ErrSessionInvalid
		}
		if token.RotatedAt != nil && now.Sub(*token.RotatedAt) > refreshGrace {
			reused = session.ID
			return s.revoke(tx.Where("id = ?", session.ID), RevokedReuse) // committed; the caller gets the error below
		}
		var user models.User
		if err := tx.First(&user, session.UserID).Error; err != nil || user.SuspendedAt != nil {
			return ErrSessionInvalid
		}
		if token.RotatedAt == nil {
			if err := tx.Model(&token).Update("rotated_at", now).Error; err != nil {
				return fmt.Errorf("rotate refresh token: %w", err)
			}
		}
		session.LastUsedAt, session.ExpiresAt = now, now.Add(s.cfg.RefreshTTL)
		if err := tx.Model(&session).Updates(map[string]any{"last_used_at": now, "expires_at": session.ExpiresAt, "ip": cut(device.IP, 64), "user_agent": cut(device.UserAgent, 255)}).Error; err != nil {
			return fmt.Errorf("extend session: %w", err)
		}
		var err error
		out, err = s.issue(tx, &user, &session)
		return err
	})
	if err != nil {
		return nil, err
	}
	if reused != "" {
		slog.WarnContext(ctx, "refresh token reuse, session revoked", "session_id", reused)
		return nil, ErrSessionInvalid
	}
	return out, nil
}

// revoke ends the sessions q selects.
func (s *Service) revoke(q *gorm.DB, reason string) error {
	if err := q.Model(&models.Session{}).Where("revoked_at IS NULL").Updates(map[string]any{"revoked_at": s.now(), "revoked_reason": reason}).Error; err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return nil
}

// RevokeAll ends every session of a user inside the caller's transaction,
// except keepSession when it is not empty. Calendar addresses go too: whoever
// had the account may have made one.
func (s *Service) RevokeAll(tx *gorm.DB, userID uint, reason, keepSession string) error {
	if err := tx.Delete(&models.CalendarFeed{}, "user_id = ?", userID).Error; err != nil {
		return fmt.Errorf("revoke calendar feeds: %w", err)
	}
	q := tx.Where("user_id = ?", userID)
	if keepSession != "" {
		q = q.Where("id <> ?", keepSession)
	}
	return s.revoke(q, reason)
}

// Logout ends the session a refresh token belongs to. An unknown token is not
// an error: the caller is signed out either way.
func (s *Service) Logout(ctx context.Context, raw string) error {
	db := s.db.WithContext(ctx)
	return s.revoke(db.Where("id = (?)", db.Model(&models.RefreshToken{}).Select("session_id").Where("token_hash = ?", HashSecret(raw))), RevokedLogout)
}

func (s *Service) newToken(tx *gorm.DB, userID uint, kind string, life time.Duration) (string, error) {
	raw, hash, err := NewSecret()
	if err != nil {
		return "", err
	}
	now := s.now()
	if err := tx.Create(&models.UserToken{TokenHash: hash, UserID: userID, Kind: kind, ExpiresAt: now.Add(life), CreatedAt: now}).Error; err != nil {
		return "", fmt.Errorf("save %s token: %w", kind, err)
	}
	return raw, nil
}

// consume uses a one-time token up. The DELETE decides which of several
// concurrent requests wins.
func (s *Service) consume(tx *gorm.DB, raw, kind string) (uint, error) {
	var used []models.UserToken
	if err := tx.Clauses(clause.Returning{}).Where("token_hash = ? AND kind = ? AND expires_at > ?", HashSecret(raw), kind, s.now()).Delete(&used).Error; err != nil {
		return 0, fmt.Errorf("use %s token: %w", kind, err)
	}
	if len(used) != 1 {
		return 0, ErrTokenInvalid
	}
	// Other open links of the same kind are obsolete now.
	if err := tx.Delete(&models.UserToken{}, "user_id = ? AND kind = ?", used[0].UserID, kind).Error; err != nil {
		return 0, fmt.Errorf("drop %s tokens: %w", kind, err)
	}
	return used[0].UserID, nil
}

func (s *Service) sendVerification(tx *gorm.DB, user *models.User) error {
	raw, err := s.newToken(tx, user.ID, models.TokenEmailVerification, verifyTokenLife)
	if err != nil {
		return err
	}
	return s.outbox.EmailVerification(tx, user, raw)
}

// ResendVerification sends a fresh verification link. Older links stay valid
// until one of them is used, because emails can arrive in any order.
func (s *Service) ResendVerification(ctx context.Context, userID uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.First(&user, userID).Error; err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		if user.IsVerified {
			return ErrVerified
		}
		return s.sendVerification(tx, &user)
	})
}

func (s *Service) VerifyEmail(ctx context.Context, raw string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		userID, err := s.consume(tx, raw, models.TokenEmailVerification)
		if err != nil {
			return err
		}
		return tx.Model(&models.User{}).Where("id = ?", userID).Update("is_verified", true).Error
	})
}

// ForgotPassword sends a reset link when the account exists. The caller must
// not reveal whether it does.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		err := tx.First(&user, "email = ?", models.NormalizeEmail(email)).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		raw, err := s.newToken(tx, user.ID, models.TokenPasswordReset, resetTokenLife)
		if err != nil {
			return err
		}
		return s.outbox.PasswordReset(tx, &user, raw)
	})
}

// ResetPassword sets a new password with a reset link and signs every device
// out. Following the link also proves that the mailbox belongs to the user, so
// whatever somebody else added to the account before goes too: a Google link,
// and on an address nobody had proved yet, a second factor.
func (s *Service) ResetPassword(ctx context.Context, raw, password string) error {
	// Checked before the token is used up, so a weak choice can be corrected.
	if err := CheckPassword(password, ""); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		userID, err := s.consume(tx, raw, models.TokenPasswordReset)
		if err != nil {
			return err
		}
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&user, userID).Error; err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		if !user.IsVerified {
			if err := s.dropTwoFactor(tx, &user); err != nil {
				return err
			}
		}
		// Somebody who came with Google and creates their first password keeps it.
		if user.GoogleSub != nil && (!user.IsVerified || user.Password != "") {
			if err := tx.Model(&user).Update("google_sub", nil).Error; err != nil {
				return fmt.Errorf("unlink Google: %w", err)
			}
			if err := s.outbox.SecurityChanged(tx, &user, models.SecurityGoogleUnlinked, s.now()); err != nil {
				return err
			}
		}
		if err := tx.Model(&user).Updates(map[string]any{"password": hash, "is_verified": true}).Error; err != nil {
			return fmt.Errorf("save password: %w", err)
		}
		if err := s.RevokeAll(tx, userID, RevokedPassword, ""); err != nil {
			return err
		}
		return s.outbox.PasswordChanged(tx, &user, s.now())
	})
}

// Authenticate resolves an access token. The session and the account are read
// on every request, so a logout, suspension or role change applies at once.
func (s *Service) Authenticate(ctx context.Context, raw string) (*Claims, error) {
	userID, sessionID, err := parseAccessToken([]byte(s.cfg.Secret), raw, s.now)
	if err != nil {
		return nil, apierr.Unauthenticated
	}
	var row struct {
		Role        string
		IsVerified  bool
		TwoFactorAt *time.Time
	}
	res := s.db.WithContext(ctx).Raw(`SELECT u.role, u.is_verified, u.two_factor_at FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.user_id = ? AND s.revoked_at IS NULL AND s.expires_at > ? AND u.suspended_at IS NULL AND u.deleted_at IS NULL`,
		sessionID, userID, s.now()).Scan(&row)
	if res.Error != nil {
		return nil, fmt.Errorf("load session: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrSessionInvalid
	}
	claims := &Claims{UserID: userID, SessionID: sessionID, Role: row.Role, Verified: row.IsVerified}
	if s.needsTwoFactor(row.Role, row.TwoFactorAt) {
		claims.Role, claims.NeedsTwoFactor = models.RoleUser, true
	}
	return claims, nil
}

func (s *Service) needsTwoFactor(role string, since *time.Time) bool {
	return s.cfg.AdminTwoFactor && role == models.RoleAdmin && since == nil
}

// Housekeep removes expired tokens and old sessions.
func (s *Service) Housekeep(ctx context.Context) error {
	db, now := s.db.WithContext(ctx), s.now()
	return errors.Join(
		db.Delete(&models.UserToken{}, "expires_at < ?", now).Error,
		db.Delete(&models.Session{}, "expires_at < ? OR revoked_at < ?", now.Add(-sessionHistory), now.Add(-sessionHistory)).Error,
		// Messages carry names and appointments. The privacy page promises this.
		db.Delete(&models.Notification{}, "created_at < ? AND status IN ?", now.Add(-messageHistory),
			[]string{models.NotificationStatusSent, models.NotificationStatusSkipped, models.NotificationStatusDeadLetter}).Error,
	)
}
